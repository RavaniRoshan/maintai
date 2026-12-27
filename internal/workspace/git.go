package workspace

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// SandboxWorkspace holds an isolated runtime copy of a pinned Git revision.
type SandboxWorkspace struct {
	RunID      string
	BaseDir    string // stateDir/runs/<runID>
	MirrorDir  string // private bare git store (never mounted in sandbox)
	WorkDir    string // sanitized regular-file workspace mounted in sandbox
	ScratchDir string // disposable home/tmp scratch
	BaseRev    string
}

// PrepareSandboxWorkspace creates a private Git store for baseRev and extracts a clean, hook-free
// snapshot into WorkDir without exposing service Git metadata or user dirty files (§19).
func PrepareSandboxWorkspace(ctx context.Context, stateDir, repoRoot, baseRev, runID string) (*SandboxWorkspace, error) {
	if stateDir == "" || repoRoot == "" || baseRev == "" || runID == "" {
		return nil, core.InvalidInput("invalid_workspace_args", "stateDir, repoRoot, baseRev, and runID are required")
	}

	baseDir := filepath.Join(stateDir, "runs", runID)
	mirrorDir := filepath.Join(baseDir, "mirror.git")
	workDir := filepath.Join(baseDir, "work")
	scratchDir := filepath.Join(baseDir, "scratch")

	_ = os.RemoveAll(baseDir)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, fmt.Errorf("create workDir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(scratchDir, "home"), 0o700); err != nil {
		return nil, fmt.Errorf("create scratchDir: %w", err)
	}

	// Clone bare committed history locally with hooks/filters/submodules disabled.
	if err := runGit(ctx, "", "clone", "--bare", "--no-hardlinks", repoRoot, mirrorDir); err != nil {
		_ = os.RemoveAll(baseDir)
		return nil, core.WrapBlocked("git_mirror_clone_failed", "failed to create isolated git mirror", err)
	}

	// Verify exact baseRev exists in mirrorDir and extract regular files via git archive (no .git in WorkDir).
	if _, err := runGitOutput(ctx, mirrorDir, "rev-parse", "--verify", baseRev+"^{commit}"); err != nil {
		_ = os.RemoveAll(baseDir)
		return nil, core.InvalidInput("invalid_base_revision", fmt.Sprintf("commit %s not found: %v", baseRev, err))
	}

	tarBytes, err := runGitBytes(ctx, mirrorDir, "archive", "--format=tar", baseRev)
	if err != nil {
		_ = os.RemoveAll(baseDir)
		return nil, core.WrapBlocked("git_archive_failed", "failed to archive pinned base revision", err)
	}

	if err := extractSafeTar(tarBytes, workDir); err != nil {
		_ = os.RemoveAll(baseDir)
		return nil, err
	}

	return &SandboxWorkspace{
		RunID:      runID,
		BaseDir:    baseDir,
		MirrorDir:  mirrorDir,
		WorkDir:    workDir,
		ScratchDir: scratchDir,
		BaseRev:    baseRev,
	}, nil
}

// MaterializeDisposableGit initializes a detached local single-commit Git repository inside WorkDir
// when an engine (such as codex exec) expects a local .git repo, without linking mirrorDir or remotes.
func (w *SandboxWorkspace) MaterializeDisposableGit(ctx context.Context) error {
	if err := runGit(ctx, w.WorkDir, "init", "-b", "main"); err != nil {
		return err
	}
	if err := runGit(ctx, w.WorkDir, "add", "."); err != nil {
		return err
	}
	return runGitWithAuthor(ctx, w.WorkDir, "commit", "-m", "disposable base snapshot")
}

// ApplyPatch applies unified diff bytes onto WorkDir using git apply in a clean runtime-owned staging worktree.
func (w *SandboxWorkspace) ApplyPatch(ctx context.Context, patch string) error {
	if strings.TrimSpace(patch) == "" {
		return nil
	}
	stageDir := filepath.Join(w.BaseDir, "patch-stage")
	_ = os.RemoveAll(stageDir)
	defer os.RemoveAll(stageDir)

	if err := runGit(ctx, w.MirrorDir, "worktree", "add", "--detach", stageDir, w.BaseRev); err != nil {
		return core.WrapBlocked("worktree_stage_failed", "failed to create staging worktree", err)
	}
	defer func() {
		_ = runGit(context.Background(), w.MirrorDir, "worktree", "remove", "--force", stageDir)
	}()

	// Sync current WorkDir state into stageDir, apply patch, then copy regular files back to WorkDir.
	if err := syncRegularFiles(w.WorkDir, stageDir); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, "git",
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.autocrlf=false",
		"-C", stageDir,
		"apply", "--whitespace=nowarn", "-",
	)
	cmd.Stdin = strings.NewReader(patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return core.WrapBlocked("patch_apply_failed", fmt.Sprintf("failed to apply patch: %s", strings.TrimSpace(string(out))), err)
	}

	if err := clearNonDotGit(w.WorkDir); err != nil {
		return err
	}
	return syncRegularFiles(stageDir, w.WorkDir)
}

// Cleanup deletes all transient workspace directories.
func (w *SandboxWorkspace) Cleanup() error {
	if w == nil || w.BaseDir == "" {
		return nil
	}
	return os.RemoveAll(w.BaseDir)
}

func extractSafeTar(data []byte, dst string) error {
	tr := tar.NewReader(bytes.NewReader(data))
	cleanDst := filepath.Clean(dst) + string(filepath.Separator)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return core.WrapBlocked("tar_extract_error", "corrupt archive from base commit", err)
		}
		name := filepath.ToSlash(filepath.Clean(hdr.Name))
		if name == "." || strings.HasPrefix(name, "../") || name == ".." || filepath.IsAbs(name) {
			return core.InvalidInput("unsafe_archive_path", fmt.Sprintf("unsafe path in base tree: %q", hdr.Name))
		}
		if name == ".git" || strings.HasPrefix(name, ".git/") {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(name))
		if !strings.HasPrefix(target, cleanDst) {
			return core.InvalidInput("unsafe_archive_path", fmt.Sprintf("path escapes workspace: %q", hdr.Name))
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o755
			if mode&0o600 == 0 {
				mode |= 0o644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeXHeader, tar.TypeXGlobalHeader:
			continue
		default:
			// Skip symlinks or special files in base tree to keep sandbox hermetically regular-file only.
			continue
		}
	}
	return nil
}

func runGit(ctx context.Context, dir string, args ...string) error {
	_, err := runGitOutput(ctx, dir, args...)
	return err
}

func runGitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	b, err := runGitBytes(ctx, dir, args...)
	return string(b), err
}

func runGitBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	full := []string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.autocrlf=false",
		"-c", "protocol.file.allow=always",
		"-c", "credential.helper=",
	}
	if dir != "" {
		full = append(full, "-C", dir)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %v: %w (%s)", args, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func runGitWithAuthor(ctx context.Context, dir string, args ...string) error {
	full := append([]string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "user.name=Maintainer",
		"-c", "user.email=maintainer@local",
		"-C", dir,
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w (%s)", args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func clearNonDotGit(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() == ".git" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func syncRegularFiles(src, dst string) error {
	// Remove existing non-.git entries in dst before copying src.
	if err := clearNonDotGit(dst); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return core.Blocked("unsafe_file_type", fmt.Sprintf("non-regular file %q rejected during sync", filepath.ToSlash(rel)))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, info.Mode().Perm())
	})
}
