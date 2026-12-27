package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

// WriteTextCandidate applies bounded full-text proposals in a disposable workspace.
// Normal diff collection and independent verification still gate the result.
func (w *SandboxWorkspace) WriteTextCandidate(edits map[string]string, writePaths, protectedPaths []string) error {
	if len(protectedPaths) == 0 {
		protectedPaths = policy.DefaultProtectedPaths
	}
	root, err := os.OpenRoot(w.WorkDir)
	if err != nil {
		return err
	}
	defer root.Close()
	names := make([]string, 0, len(edits))
	folded := map[string]bool{}
	for path, content := range edits {
		if !policy.IsPathAllowed(path, writePaths, protectedPaths) {
			return core.AuthDenied("write_path_violation", "candidate file is outside the effective write paths")
		}
		fold := strings.ToLower(path)
		if folded[fold] {
			return core.AuthDenied("candidate_case_collision", "candidate file names collide")
		}
		folded[fold] = true
		if len(content) > 32<<10 || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
			return core.ResourceLimit("candidate_file_limit", "candidate text file exceeds the permitted format or size")
		}
		info, err := root.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && !info.Mode().IsRegular() {
			return core.AuthDenied("candidate_file_type", "candidate target must be a regular file")
		}
		names = append(names, path)
	}
	slices.Sort(names)
	for _, path := range names {
		if err := root.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := root.WriteFile(path, []byte(edits[path]), 0644); err != nil {
			return err
		}
	}
	return nil
}
