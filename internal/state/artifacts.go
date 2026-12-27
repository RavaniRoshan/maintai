package state

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/google/uuid"
)

// ArtifactRecord captures a stored private artifact file.
type ArtifactRecord struct {
	ArtifactID string `json:"artifactId"`
	TaskID     string `json:"taskId"`
	Kind       string `json:"kind"`
	RelPath    string `json:"relPath"`
	AbsPath    string `json:"absPath"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"sizeBytes"`
	CreatedAt  string `json:"createdAt"`
}

// ArtifactStore persists task artifacts inside an isolated root directory.
type ArtifactStore struct {
	rootDir string
	store   *Store
}

// PutBytes safely writes data under rootDir/<taskID>/<kind>/<name> and records metadata in SQLite.
func (a *ArtifactStore) PutBytes(ctx context.Context, taskID, kind, name string, data []byte) (ArtifactRecord, error) {
	for _, seg := range []string{taskID, kind, name} {
		if err := validateSegment(seg); err != nil {
			return ArtifactRecord{}, err
		}
	}
	rel := filepath.Join(taskID, kind, name)
	abs := filepath.Join(a.rootDir, rel)
	if !strings.HasPrefix(abs, filepath.Clean(a.rootDir)+string(filepath.Separator)) {
		return ArtifactRecord{}, core.InvalidInput("artifact_path_escape", "artifact path escapes root directory")
	}

	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return ArtifactRecord{}, fmt.Errorf("create artifact dir: %w", err)
	}
	if err := os.WriteFile(abs, data, 0o600); err != nil {
		return ArtifactRecord{}, fmt.Errorf("write artifact: %w", err)
	}

	sum := sha256.Sum256(data)
	rec := ArtifactRecord{
		ArtifactID: "art_" + uuid.NewString()[:8],
		TaskID:     taskID,
		Kind:       kind,
		RelPath:    filepath.ToSlash(rel),
		AbsPath:    abs,
		SHA256:     hex.EncodeToString(sum[:]),
		SizeBytes:  int64(len(data)),
		CreatedAt:  a.store.nowStr(),
	}

	if _, err := a.store.db.ExecContext(ctx, `
		INSERT INTO artifacts (artifact_id, task_id, kind, rel_path, sha256, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, rec.ArtifactID, rec.TaskID, rec.Kind, rec.RelPath, rec.SHA256, rec.SizeBytes, rec.CreatedAt); err != nil {
		return ArtifactRecord{}, err
	}
	return rec, nil
}

func validateSegment(seg string) error {
	if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) || strings.ContainsRune(seg, '\x00') {
		return core.InvalidInput("invalid_artifact_path", fmt.Sprintf("unsafe artifact path segment %q", seg))
	}
	return nil
}
