package inventory

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// ExportManifest writes yamlContent to targetPath only with explicit consent.
// When targetPath already exists and force is false, it refuses to overwrite (R02/T02).
func ExportManifest(targetPath, yamlContent string, force bool) error {
	if targetPath == "" {
		return core.InvalidInput("empty_export_path", "export path cannot be empty")
	}
	if _, err := os.Lstat(targetPath); err == nil && !force {
		return core.Blocked("export_exists", fmt.Sprintf("destination %s already exists; pass --force to replace", targetPath))
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return fmt.Errorf("create export dir: %w", err)
	}
	return os.WriteFile(targetPath, []byte(yamlContent), 0o644)
}
