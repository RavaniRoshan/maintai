package state

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// BackupManifest records checksums for a consistent SQLite + artifacts backup (§24, R23).
type BackupManifest struct {
	Version   int               `json:"version"`
	CreatedAt string            `json:"createdAt"`
	Files     map[string]string `json:"files"` // relative path -> sha256 hex
}

// Backup writes a consistent snapshot of SQLite state (via VACUUM INTO) and private artifacts to outDir.
func (s *Store) Backup(ctx context.Context, outDir string) error {
	if outDir == "" {
		return core.InvalidInput("empty_backup_dir", "backup output directory is required")
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return err
	}

	dbOut := filepath.Join(outDir, "state.db")
	_ = os.Remove(dbOut)
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dbOut); err != nil {
		return fmt.Errorf("sqlite vacuum into backup: %w", err)
	}

	artOut := filepath.Join(outDir, "artifacts")
	_ = os.RemoveAll(artOut)
	if err := os.MkdirAll(artOut, 0o700); err != nil {
		return err
	}
	if s.artifacts != nil && s.artifacts.rootDir != "" {
		if _, err := os.Stat(s.artifacts.rootDir); err == nil {
			if err := copyDirContents(s.artifacts.rootDir, artOut); err != nil {
				return err
			}
		}
	}

	files, err := hashDirFiles(outDir)
	if err != nil {
		return err
	}
	manifest := BackupManifest{
		Version:   1,
		CreatedAt: s.nowStr(),
		Files:     files,
	}
	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "manifest.json"), append(b, '\n'), 0o600)
}

// RestoreBackup verifies manifest checksums, restores into an isolated destination, checks SQLite
// integrity, expires stale leases, and pauses all registrations before returning the opened Store (§24, T23).
func RestoreBackup(ctx context.Context, backupDir, dstDBPath, dstArtifactsDir string, clk core.Clock) (*Store, error) {
	manifestBytes, err := os.ReadFile(filepath.Join(backupDir, "manifest.json"))
	if err != nil {
		return nil, core.InvalidInput("backup_manifest_missing", fmt.Sprintf("missing backup manifest.json: %v", err))
	}
	var manifest BackupManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, core.InvalidInput("backup_manifest_invalid", err.Error())
	}

	for rel, expectedHash := range manifest.Files {
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || clean == ".." || len(clean) >= 3 && clean[:3] == "../" {
			return nil, core.InvalidInput("unsafe_backup_path", fmt.Sprintf("unsafe path %q in backup manifest", rel))
		}
		got, err := sha256File(filepath.Join(backupDir, clean))
		if err != nil || got != expectedHash {
			return nil, core.Blocked("backup_checksum_mismatch", fmt.Sprintf("backup integrity failure at %s", rel))
		}
	}

	if err := os.MkdirAll(filepath.Dir(dstDBPath), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dstArtifactsDir, 0o700); err != nil {
		return nil, err
	}
	if err := copyFile(filepath.Join(backupDir, "state.db"), dstDBPath, 0o600); err != nil {
		return nil, fmt.Errorf("restore state.db: %w", err)
	}
	srcArt := filepath.Join(backupDir, "artifacts")
	if _, err := os.Stat(srcArt); err == nil {
		if err := copyDirContents(srcArt, dstArtifactsDir); err != nil {
			return nil, fmt.Errorf("restore artifacts: %w", err)
		}
	}

	st, err := OpenStore(ctx, dstDBPath, dstArtifactsDir, clk)
	if err != nil {
		return nil, err
	}

	var integrity string
	if err := st.db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		_ = st.Close()
		return nil, core.Blocked("sqlite_integrity_failed", fmt.Sprintf("SQLite integrity check failed: %s (%v)", integrity, err))
	}

	if _, err := st.RecoverAfterRestart(ctx); err != nil {
		_ = st.Close()
		return nil, err
	}
	if err := st.SetDaemonPaused(ctx, true, "restored from backup; operator verification required before resuming"); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

func hashDirFiles(root string) (map[string]string, error) {
	out := make(map[string]string)
	var paths []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if slash == "manifest.json" {
			return nil
		}
		paths = append(paths, slash)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	for _, rel := range paths {
		sum, err := sha256File(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		out[rel] = sum
	}
	return out, nil
}

func sha256File(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyDirContents(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		return copyFile(p, target, 0o600)
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
