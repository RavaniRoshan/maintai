package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

// DiffResult captures the verified candidate tree, unified patch, and changed relative paths.
type DiffResult struct {
	CandidateTree string
	Patch         string
	ChangedFiles  []string
}

// CollectDiff inspects WorkDir against the pinned base commit in MirrorDir, rejects disallowed file
// types, symlinks, and out-of-scope edits, and computes an authoritative Git patch + tree SHA (§19).
func CollectDiff(ctx context.Context, ws *SandboxWorkspace, writePaths, protectedPaths []string) (DiffResult, error) {
	if ws == nil {
		return DiffResult{}, core.InvalidInput("nil_workspace", "workspace is nil")
	}
	if len(protectedPaths) == 0 {
		protectedPaths = policy.DefaultProtectedPaths
	}

	// Validate every entry in WorkDir using Lstat before staging into MirrorDir.
	err := filepath.WalkDir(ws.WorkDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(ws.WorkDir, p)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == ".git" || strings.HasPrefix(relSlash, ".git/") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return core.AuthDenied("symlink_forbidden", fmt.Sprintf("symlink %q is forbidden in candidate workspace", relSlash))
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return core.AuthDenied("special_file_forbidden", fmt.Sprintf("non-regular file %q is forbidden in candidate workspace", relSlash))
		}
		return nil
	})
	if err != nil {
		return DiffResult{}, err
	}

	stageDir := filepath.Join(ws.BaseDir, "diff-stage")
	_ = os.RemoveAll(stageDir)
	defer os.RemoveAll(stageDir)

	if err := runGit(ctx, ws.MirrorDir, "worktree", "add", "--detach", stageDir, ws.BaseRev); err != nil {
		return DiffResult{}, core.WrapBlocked("diff_stage_failed", "failed to create diff staging worktree", err)
	}
	defer func() {
		_ = runGit(context.Background(), ws.MirrorDir, "worktree", "remove", "--force", stageDir)
	}()

	if err := syncRegularFiles(ws.WorkDir, stageDir); err != nil {
		return DiffResult{}, err
	}

	if err := runGit(ctx, stageDir, "add", "-A"); err != nil {
		return DiffResult{}, core.WrapBlocked("git_add_failed", "failed to stage candidate diff", err)
	}

	nameStatus, err := runGitOutput(ctx, stageDir, "diff", "--cached", "--name-only")
	if err != nil {
		return DiffResult{}, core.WrapBlocked("git_diff_names_failed", "failed to list changed paths", err)
	}

	var changed []string
	changedSet := make(map[string]struct{})
	for _, line := range strings.Split(strings.TrimSpace(nameStatus), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !policy.IsPathAllowed(line, writePaths, protectedPaths) {
			return DiffResult{}, core.AuthDenied("write_path_violation", fmt.Sprintf("candidate modified %q outside allowed writePaths %v", line, writePaths))
		}
		changed = append(changed, line)
		changedSet[line] = struct{}{}
	}
	sort.Strings(changed)

	if err := checkCandidateCaseCollisions(ctx, stageDir, changedSet); err != nil {
		return DiffResult{}, err
	}

	patchOut, err := runGitOutput(ctx, stageDir, "diff", "--cached", "--binary")
	if err != nil {
		return DiffResult{}, core.WrapBlocked("git_diff_patch_failed", "failed to compute candidate patch", err)
	}

	treeOut, err := runGitOutput(ctx, stageDir, "write-tree")
	if err != nil {
		return DiffResult{}, core.WrapBlocked("git_write_tree_failed", "failed to compute candidate tree hash", err)
	}

	return DiffResult{
		CandidateTree: strings.TrimSpace(treeOut),
		Patch:         patchOut,
		ChangedFiles:  changed,
	}, nil
}

func checkCandidateCaseCollisions(ctx context.Context, stageDir string, changedSet map[string]struct{}) error {
	if len(changedSet) == 0 {
		return nil
	}
	raw, err := runGitBytes(ctx, stageDir, "ls-files", "-z")
	if err != nil {
		return err
	}
	seenLower := make(map[string]string)
	for _, entry := range strings.Split(string(raw), "\x00") {
		if entry == "" {
			continue
		}
		lower := strings.ToLower(entry)
		if prev, exists := seenLower[lower]; exists && prev != entry {
			_, prevChanged := changedSet[prev]
			_, curChanged := changedSet[entry]
			if prevChanged || curChanged {
				return core.InvalidInput("case_colliding_path", fmt.Sprintf("case-colliding paths in candidate tree: %q and %q", prev, entry))
			}
		} else {
			seenLower[lower] = entry
		}
	}
	return nil
}
