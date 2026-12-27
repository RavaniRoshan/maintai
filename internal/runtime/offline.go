package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/contracts"
	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

// OfflineKitManifest documents preloaded offline artifacts and architecture (§27, B17).
type OfflineKitManifest struct {
	Version          int      `json:"version"`
	Architecture     string   `json:"architecture"`
	OS               string   `json:"os"`
	GoVersion        string   `json:"goVersion"`
	OfflineMode      bool     `json:"offlineMode"`
	LicenseCandidate string   `json:"licenseCandidate"`
	Files            []string `json:"files"`
	CreatedAt        string   `json:"createdAt"`
}

// ExportOfflineKit writes contracts, templates, license inventory, and SHA256SUMS for air-gapped hosts (§27).
func (s *Service) ExportOfflineKit(ctx context.Context, outDir string) error {
	_ = ctx
	if outDir == "" {
		return core.InvalidInput("empty_kit_dir", "offline kit output directory is required")
	}
	if err := os.MkdirAll(filepath.Join(outDir, "contracts"), 0o755); err != nil {
		return err
	}

	var files []string
	err := fs.WalkDir(contracts.FS, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
			return walkErr
		}
		b, err := fs.ReadFile(contracts.FS, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(filepath.Join("contracts", p))
		if err := os.WriteFile(filepath.Join(outDir, rel), b, 0o644); err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return err
	}

	tmpl := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["/usr/local/bin/maintainer-worker"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 120
    kind: pytest
`
	if err := os.WriteFile(filepath.Join(outDir, "installation.template.yaml"), []byte(tmpl), 0o644); err != nil {
		return err
	}
	files = append(files, "installation.template.yaml")

	licenseInv := `# Third-Party License Inventory (Offline Kit)
- github.com/RavaniRoshan/maintai: Apache-2.0
- gopkg.in/yaml.v3@v3.0.1: MIT / Apache-2.0
- github.com/santhosh-tekuri/jsonschema/v6@v6.0.3: Apache-2.0
- modernc.org/sqlite@v1.60.1: BSD-3-Clause (SQLite C translation in Public Domain)
- github.com/google/uuid@v1.6.0: BSD-3-Clause
- golang.org/x/sys@v0.48.0: BSD-3-Clause
- golang.org/x/text@v0.14.0: BSD-3-Clause
`
	if err := os.WriteFile(filepath.Join(outDir, "LICENSES.md"), []byte(licenseInv), 0o644); err != nil {
		return err
	}
	files = append(files, "LICENSES.md")
	sort.Strings(files)

	man := OfflineKitManifest{
		Version:          1,
		Architecture:     runtime.GOARCH,
		OS:               runtime.GOOS,
		GoVersion:        runtime.Version(),
		OfflineMode:      true,
		LicenseCandidate: "Apache-2.0",
		Files:            files,
		CreatedAt:        s.clock.Now().UTC().Format(time.RFC3339Nano),
	}
	manBytes, _ := json.MarshalIndent(man, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, "bundle-manifest.json"), append(manBytes, '\n'), 0o644); err != nil {
		return err
	}
	files = append(files, "bundle-manifest.json")
	sort.Strings(files)

	var sums strings.Builder
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		sums.WriteString(fmt.Sprintf("%s  %s\n", hex.EncodeToString(h[:]), rel))
	}
	return os.WriteFile(filepath.Join(outDir, "SHA256SUMS"), []byte(sums.String()), 0o644)
}

// VerifyOfflineKit checks SHA256SUMS and bundle-manifest.json locally with zero network access (§27).
func (s *Service) VerifyOfflineKit(ctx context.Context, kitDir string) error {
	_ = ctx
	rawSums, err := os.ReadFile(filepath.Join(kitDir, "SHA256SUMS"))
	if err != nil {
		return core.Blocked("offline_kit_sums_missing", fmt.Sprintf("missing SHA256SUMS: %v", err))
	}
	lines := strings.Split(strings.TrimSpace(string(rawSums)), "\n")
	if len(lines) == 0 {
		return core.Blocked("offline_kit_empty", "SHA256SUMS is empty")
	}
	for _, line := range lines {
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) != 2 {
			return core.Blocked("offline_kit_malformed", "malformed SHA256SUMS line")
		}
		expected, rel := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		clean := filepath.Clean(rel)
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return core.InvalidInput("offline_kit_unsafe_path", fmt.Sprintf("unsafe path %q", rel))
		}
		b, err := os.ReadFile(filepath.Join(kitDir, clean))
		if err != nil {
			return core.Blocked("offline_kit_missing_file", fmt.Sprintf("missing file %s: %v", rel, err))
		}
		h := sha256.Sum256(b)
		if hex.EncodeToString(h[:]) != expected {
			return core.Blocked("offline_kit_checksum_mismatch", fmt.Sprintf("checksum mismatch for %s", rel))
		}
	}
	return nil
}

// CheckModelEndpoint validates local/private endpoint policy and checks reachability without any external fallback (R14, T14).
func CheckModelEndpoint(ctx context.Context, binding policy.EngineBinding) error {
	if binding.EndpointURL == "" {
		return nil
	}
	u, err := url.Parse(binding.EndpointURL)
	if err != nil || u.Hostname() == "" {
		return core.InvalidInput("invalid_endpoint_url", fmt.Sprintf("invalid endpointURL %q", binding.EndpointURL))
	}
	host := strings.ToLower(u.Hostname())
	isLoopback := host == "127.0.0.1" || host == "localhost" || host == "::1"

	if (binding.ModelDestination == "local-only" || binding.NetworkPolicy == "deny") && !isLoopback {
		return core.AuthDenied("external_endpoint_denied", fmt.Sprintf("local-only/deny-network policy forbids non-loopback endpoint %q", binding.EndpointURL))
	}
	if binding.ModelDestination == "private-lan" && len(binding.AllowedEgressHosts) > 0 && !isLoopback {
		allowed := false
		for _, h := range binding.AllowedEgressHosts {
			if strings.EqualFold(h, host) {
				allowed = true
				break
			}
		}
		if !allowed {
			return core.AuthDenied("unapproved_egress_host", fmt.Sprintf("endpoint host %q not in allowedEgressHosts", host))
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, binding.EndpointURL, nil)
	if err != nil {
		return core.MissingCapability("model_endpoint_unreachable", err.Error())
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return core.MissingCapability("model_endpoint_unreachable", fmt.Sprintf("configured model endpoint %s unavailable (no external fallback): %v", binding.EndpointURL, err))
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		return core.MissingCapability("model_endpoint_unhealthy", fmt.Sprintf("configured model endpoint %s returned HTTP %d (no external fallback)", binding.EndpointURL, resp.StatusCode))
	}
	return nil
}
