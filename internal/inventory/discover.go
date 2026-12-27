package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"gopkg.in/yaml.v3"
)

// DiscoverInput parameterizes read-only repository discovery (§14).
type DiscoverInput struct {
	RepoRoot         string
	RepoID           string
	ActiveGeneration int
	Validator        *policy.Validator
	Installation     policy.InstallationConfig
}

// CapabilityStatus distinguishes configured, available, inferred, and blocked capabilities (§14).
type CapabilityStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "available", "inferred", "blocked", "unavailable"
	Detail string `json:"detail"`
}

// DiscoveryReport captures the deterministic read-only assessment of a checkout.
type DiscoveryReport struct {
	RepoID              string             `json:"repoId"`
	RepoRoot            string             `json:"repoRoot"`
	BaseRev             string             `json:"baseRev"`
	DirtyWorkingTree    bool               `json:"dirtyWorkingTree"`
	Stack               string             `json:"stack"`
	Capabilities        []CapabilityStatus `json:"capabilities"`
	MissingDependencies []string           `json:"missingDependencies"`
	Warnings            []string           `json:"warnings"`
	CandidateManifest   core.Manifest      `json:"candidateManifest"`
	ManifestYAML        string             `json:"manifestYaml"`
	ManifestFromRepo    bool               `json:"manifestFromRepo"`
	Plan                PlanProposal       `json:"plan"`
}

// PlanProposal is a deterministic preview of repository registration and capability bindings.
type PlanProposal struct {
	RoutingDigest     string           `json:"routingDigest,omitempty"`
	Routes            []RoutingPreview `json:"routes,omitempty"`
	PlanID            string           `json:"planId"`
	RepoID            string           `json:"repoId"`
	BaseRev           string           `json:"baseRev"`
	ConfigDigest      string           `json:"configDigest"`
	ActiveGeneration  int              `json:"activeGeneration"`
	NextGeneration    int              `json:"nextGeneration"`
	Agents            []string         `json:"agents"`
	WritePaths        []string         `json:"writePaths"`
	Checks            []string         `json:"checks"`
	ModelDestinations []string         `json:"modelDestinations"`
	Blockers          []string         `json:"blockers"`
	Ready             bool             `json:"ready"`
}

type RoutingPreview struct {
	Profile     string               `json:"profile"`
	Model       string               `json:"model"`
	Provider    string               `json:"provider"`
	Destination string               `json:"destination"`
	Approval    bool                 `json:"approval"`
	Pricing     *policy.RoutingPrice `json:"pricingMicrosUSDPerMillionTokens"`
}

var safeNameRe = regexp.MustCompile(`[^a-z0-9-]+`)

// DiscoverRepository inspects tracked repository metadata read-only without executing project code or modifying files.
func DiscoverRepository(ctx context.Context, in DiscoverInput) (DiscoveryReport, error) {
	if in.RepoRoot == "" {
		return DiscoveryReport{}, core.InvalidInput("empty_repo_root", "repository root path is required")
	}
	absRoot, err := filepath.Abs(in.RepoRoot)
	if err != nil {
		return DiscoveryReport{}, core.InvalidInput("invalid_repo_root", err.Error())
	}
	topLevel, err := runSafeGit(ctx, absRoot, "rev-parse", "--show-toplevel")
	if err != nil {
		return DiscoveryReport{}, core.MissingCapability("not_a_git_repo", fmt.Sprintf("directory %s is not a git repository: %v", absRoot, err))
	}
	absRoot = strings.TrimSpace(topLevel)

	baseRev, err := runSafeGit(ctx, absRoot, "rev-parse", "HEAD")
	if err != nil {
		return DiscoveryReport{}, core.MissingCapability("no_head_commit", fmt.Sprintf("repository %s has no committed HEAD: %v", absRoot, err))
	}
	baseRev = strings.TrimSpace(baseRev)

	statusOut, err := runSafeGit(ctx, absRoot, "status", "--porcelain")
	if err != nil {
		return DiscoveryReport{}, core.WrapBlocked("git_status_failed", "failed to query git status", err)
	}
	dirty := strings.TrimSpace(statusOut) != ""

	lsRaw, err := runSafeGitBytes(ctx, absRoot, "ls-files", "-z")
	if err != nil {
		return DiscoveryReport{}, core.WrapBlocked("git_ls_files_failed", "failed to list tracked files", err)
	}
	tracked := parseNullList(lsRaw)

	var warnings []string
	if dirty {
		warnings = append(warnings, "working tree has uncommitted changes; discovery and executions use pinned commit HEAD only")
	}
	warnings = append(warnings, detectOutsideSymlinks(absRoot)...)

	stack, inferredCheck, missingDeps := analyzeTrackedFiles(absRoot, tracked)
	repoName := sanitizeName(filepath.Base(absRoot))
	repoID := in.RepoID
	if repoID == "" {
		repoID = deriveRepoID(ctx, absRoot)
	}

	var manifest core.Manifest
	var manifestYAML string
	fromRepo := false

	// Check committed .maintainer/maintainer.yaml first; warn if uncommitted draft exists.
	if rawCommitted, err := runSafeGitBytes(ctx, absRoot, "show", "HEAD:.maintainer/maintainer.yaml"); err == nil && len(bytes.TrimSpace(rawCommitted)) > 0 {
		if in.Validator != nil {
			m, parseErr := in.Validator.ParseManifest(rawCommitted)
			if parseErr != nil {
				return DiscoveryReport{}, parseErr
			}
			manifest = m
			manifestYAML = string(rawCommitted)
			fromRepo = true
		}
	} else {
		if _, err := os.Lstat(filepath.Join(absRoot, ".maintainer", "maintainer.yaml")); err == nil {
			warnings = append(warnings, "uncommitted .maintainer/maintainer.yaml present in checkout; treated as unreviewed preview only")
		}
		manifest = synthesizeManifest(repoName, tracked, in.Installation)
		b, err := yaml.Marshal(manifest)
		if err != nil {
			return DiscoveryReport{}, err
		}
		manifestYAML = string(b)
		if in.Validator != nil {
			if _, err := in.Validator.ParseManifest(b); err != nil {
				return DiscoveryReport{}, err
			}
		}
	}

	caps, blockers := evaluateCapabilities(stack, inferredCheck, missingDeps, manifest, in.Installation)
	plan := buildPlanProposal(repoID, baseRev, manifest, manifestYAML, in.ActiveGeneration, blockers, in.Installation)

	return DiscoveryReport{
		RepoID:              repoID,
		RepoRoot:            absRoot,
		BaseRev:             baseRev,
		DirtyWorkingTree:    dirty,
		Stack:               stack,
		Capabilities:        caps,
		MissingDependencies: missingDeps,
		Warnings:            warnings,
		CandidateManifest:   manifest,
		ManifestYAML:        manifestYAML,
		ManifestFromRepo:    fromRepo,
		Plan:                plan,
	}, nil
}

func runSafeGit(ctx context.Context, repoDir string, args ...string) (string, error) {
	b, err := runSafeGitBytes(ctx, repoDir, args...)
	return string(b), err
}

func runSafeGitBytes(ctx context.Context, repoDir string, args ...string) ([]byte, error) {
	full := []string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "core.autocrlf=false",
		"-c", "credential.helper=",
		"-C", repoDir,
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

func parseNullList(b []byte) []string {
	parts := bytes.Split(b, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	sort.Strings(out)
	return out
}

func detectOutsideSymlinks(repoRoot string) []string {
	entries, err := os.ReadDir(repoRoot)
	if err != nil {
		return nil
	}
	var warnings []string
	cleanRoot := filepath.Clean(repoRoot) + string(filepath.Separator)
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		p := filepath.Join(repoRoot, entry.Name())
		target, err := os.Readlink(p)
		if err != nil {
			continue
		}
		resolved := target
		if !filepath.IsAbs(resolved) {
			resolved = filepath.Join(repoRoot, resolved)
		}
		resolved = filepath.Clean(resolved)
		if resolved != filepath.Clean(repoRoot) && !strings.HasPrefix(resolved, cleanRoot) {
			warnings = append(warnings, fmt.Sprintf("symlink %q points outside repository root (%s) and will never be followed", entry.Name(), target))
		}
	}
	return warnings
}

func analyzeTrackedFiles(repoRoot string, tracked []string) (stack, inferredCheck string, missingDeps []string) {
	hasPyProject := false
	hasPackageJSON := false
	hasGoMod := false
	hasPyTest := false

	seenMissing := make(map[string]struct{})
	addMissing := func(dep string) {
		if _, ok := seenMissing[dep]; !ok {
			seenMissing[dep] = struct{}{}
			missingDeps = append(missingDeps, dep)
		}
	}

	for _, rel := range tracked {
		base := filepath.Base(rel)
		switch {
		case base == "pyproject.toml" || base == "pytest.ini" || base == "setup.cfg" || strings.HasPrefix(base, "requirements"):
			hasPyProject = true
		case base == "package.json":
			hasPackageJSON = true
		case base == "go.mod":
			hasGoMod = true
		}
		if strings.HasSuffix(base, ".py") && (strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.py") || strings.Contains(rel, "tests/")) {
			hasPyTest = true
		}

		// Inspect small tracked config/hint files as data only (never follow symlinks outside repoRoot).
		if base == "docker-compose.yml" || base == "docker-compose.yaml" || base == ".env.example" || base == "pyproject.toml" || base == "README.md" {
			full := filepath.Join(repoRoot, filepath.FromSlash(rel))
			info, err := os.Lstat(full)
			if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Size() > 64*1024 {
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			lower := strings.ToLower(string(raw))
			if strings.Contains(lower, "postgres") || strings.Contains(lower, "database_url") {
				addMissing("database service hint detected (postgres / DATABASE_URL)")
			}
			if strings.Contains(lower, "redis://") {
				addMissing("cache service hint detected (redis)")
			}
		}
	}

	switch {
	case hasPyProject || hasPyTest:
		stack = "python"
		inferredCheck = "pytest"
	case hasPackageJSON:
		stack = "node"
		inferredCheck = "npm test"
	case hasGoMod:
		stack = "go"
		inferredCheck = "go test ./..."
	default:
		stack = "generic"
		inferredCheck = ""
	}
	sort.Strings(missingDeps)
	return stack, inferredCheck, missingDeps
}

func synthesizeManifest(repoName string, tracked []string, inst policy.InstallationConfig) core.Manifest {
	engine := "local-worker"
	if _, ok := inst.Engines["local-worker"]; !ok {
		for k := range inst.Engines {
			engine = k
			break
		}
	}
	checkName := "unit-tests"
	if len(inst.Checks) > 0 {
		names := make([]string, 0, len(inst.Checks))
		for k := range inst.Checks {
			names = append(names, k)
		}
		sort.Strings(names)
		checkName = names[0]
	}
	writePaths := inferWritePaths(tracked)

	return core.Manifest{
		APIVersion: "maintainer/v1",
		Kind:       "Maintainer",
		Metadata:   core.Metadata{Name: repoName},
		Spec: core.ManifestSpec{
			Mode:   "oneshot",
			Source: "local",
			Agents: []core.AgentSpec{
				{
					Name:          repoName,
					Engine:        engine,
					Instructions:  "Investigate assigned defects, add a failing regression test, and implement a minimal fix within writePaths.",
					WritePaths:    writePaths,
					Triggers:      []string{"manual"},
					Authorization: "trusted",
					Checks:        []string{checkName},
					Limits: core.AgentLimits{
						TaskSeconds:  1800,
						MaxAttempts:  3,
						MaxRevisions: 5,
						MaxParallel:  1,
					},
				},
			},
			Verification: core.VerificationSpec{
				ReadyMinimum: core.GradeV3,
				AllowDraft:   true,
			},
			Memory: core.MemorySpec{
				Observations: "scoped",
				Skills:       "approved",
			},
		},
	}
}

func inferWritePaths(tracked []string) []string {
	dirs := make(map[string]struct{})
	for _, rel := range tracked {
		parts := strings.Split(rel, "/")
		if len(parts) < 2 {
			continue
		}
		top := parts[0]
		if top == ".git" || top == ".github" || top == ".maintainer" {
			continue
		}
		if (top == "src" || top == "tests" || top == "internal" || top == "pkg") && len(parts) >= 3 {
			dirs[top+"/"+parts[1]] = struct{}{}
		} else {
			dirs[top] = struct{}{}
		}
	}
	if len(dirs) == 0 {
		return []string{"src", "tests"}
	}
	out := make([]string, 0, len(dirs))
	for d := range dirs {
		out = append(out, d)
	}
	sort.Strings(out)
	if len(out) > 16 {
		out = out[:16]
	}
	return out
}

func evaluateCapabilities(stack, inferredCheck string, missingDeps []string, m core.Manifest, inst policy.InstallationConfig) ([]CapabilityStatus, []string) {
	var caps []CapabilityStatus
	var blockers []string

	caps = append(caps, CapabilityStatus{Name: "inspect", Status: "available", Detail: "read-only git inventory ready"})
	if inferredCheck != "" {
		caps = append(caps, CapabilityStatus{Name: "profile:" + stack, Status: "inferred", Detail: "detected check profile " + inferredCheck})
	}

	hasSandbox := false
	if _, err := exec.LookPath("bwrap"); err == nil {
		caps = append(caps, CapabilityStatus{Name: "sandbox:bwrap", Status: "available", Detail: "bubblewrap namespace isolation detected"})
		hasSandbox = true
	}
	if _, err := exec.LookPath("podman"); err == nil {
		caps = append(caps, CapabilityStatus{Name: "sandbox:podman", Status: "available", Detail: "podman rootless runtime detected"})
		hasSandbox = true
	}
	if _, err := os.Stat("/usr/bin/docker"); err == nil {
		caps = append(caps, CapabilityStatus{Name: "sandbox:docker", Status: "available", Detail: "docker runtime detected"})
		hasSandbox = true
	} else if _, err := exec.LookPath("docker"); err == nil {
		caps = append(caps, CapabilityStatus{Name: "sandbox:docker", Status: "available", Detail: "docker CLI detected"})
		hasSandbox = true
	}
	if !hasSandbox {
		caps = append(caps, CapabilityStatus{Name: "sandbox", Status: "blocked", Detail: "no supported isolation binary (bwrap/podman/docker) found"})
		blockers = append(blockers, "missing sandbox runtime (bwrap/podman/docker)")
	}

	for _, ag := range m.Spec.Agents {
		eb, ok := inst.Engines[ag.Engine]
		usesContainer := ok && (eb.Sandbox == "podman" || eb.Sandbox == "docker") && eb.Image != ""
		if !ok || len(eb.Command) == 0 {
			caps = append(caps, CapabilityStatus{Name: "engine:" + ag.Engine, Status: "blocked", Detail: "no installation binding for engine " + ag.Engine})
			blockers = append(blockers, fmt.Sprintf("engine %q is not bound in installation config", ag.Engine))
		} else if _, err := exec.LookPath(eb.Command[0]); err != nil && (!usesContainer || !strings.HasPrefix(eb.Command[0], "/")) {
			caps = append(caps, CapabilityStatus{Name: "engine:" + ag.Engine, Status: "blocked", Detail: fmt.Sprintf("engine binary %q not found", eb.Command[0])})
			blockers = append(blockers, fmt.Sprintf("engine binary %q not executable/found", eb.Command[0]))
		} else {
			caps = append(caps, CapabilityStatus{Name: "engine:" + ag.Engine, Status: "available", Detail: fmt.Sprintf("bound to %s (%s)", eb.Command[0], eb.ModelDestination)})
		}

		for _, chk := range ag.Checks {
			cb, ok := inst.Checks[chk]
			if !ok || len(cb.Argv) == 0 {
				caps = append(caps, CapabilityStatus{Name: "check:" + chk, Status: "blocked", Detail: "check alias unbound in installation config"})
				blockers = append(blockers, fmt.Sprintf("check alias %q is not bound in installation config", chk))
			} else if _, err := exec.LookPath(cb.Argv[0]); err != nil && (!usesContainer || !strings.HasPrefix(cb.Argv[0], "/")) {
				caps = append(caps, CapabilityStatus{Name: "check:" + chk, Status: "blocked", Detail: fmt.Sprintf("check binary %q missing", cb.Argv[0])})
				blockers = append(blockers, fmt.Sprintf("check binary %q not found", cb.Argv[0]))
			} else {
				caps = append(caps, CapabilityStatus{Name: "check:" + chk, Status: "available", Detail: strings.Join(cb.Argv, " ")})
			}
		}
	}

	for _, dep := range missingDeps {
		caps = append(caps, CapabilityStatus{Name: "service-hint", Status: "unavailable", Detail: dep})
	}
	return caps, blockers
}

func deriveRepoID(ctx context.Context, absRoot string) string {
	remote, err := runSafeGit(ctx, absRoot, "remote", "get-url", "origin")
	seed := absRoot
	if err == nil && strings.TrimSpace(remote) != "" {
		seed = strings.TrimSpace(remote)
	}
	sum := sha256.Sum256([]byte(seed))
	return "repo_" + hex.EncodeToString(sum[:8])
}

func sanitizeName(raw string) string {
	s := strings.ToLower(raw)
	s = safeNameRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = "repo-" + s
	}
	if len(s) > 63 {
		s = s[:63]
	}
	return strings.TrimRight(s, "-")
}

func buildPlanProposal(repoID, baseRev string, m core.Manifest, manifestYAML string, activeGen int, blockers []string, inst policy.InstallationConfig) PlanProposal {
	cfgSum := sha256.Sum256([]byte(manifestYAML))
	cfgDigest := hex.EncodeToString(cfgSum[:])
	var routingDigest string
	var routes []RoutingPreview
	if inst.Routing != nil {
		routingDigest = inst.Routing.Digest
		sum := sha256.Sum256([]byte(cfgDigest + ":" + routingDigest))
		cfgDigest = hex.EncodeToString(sum[:])
		profiles := make([]string, 0, len(inst.Routing.Profiles))
		for name := range inst.Routing.Profiles {
			profiles = append(profiles, name)
		}
		sort.Strings(profiles)
		for _, profile := range profiles {
			for _, name := range inst.Routing.Profiles[profile] {
				model := inst.Routing.Models[name]
				provider := inst.Routing.Providers[model.Provider]
				approval := model.RequireApproval
				if esc := inst.Routing.Routing.Escalation; esc != nil {
					for _, tier := range esc.Tiers {
						if tier.Profile == profile && tier.RequireApproval {
							approval = true
						}
					}
				}
				routes = append(routes, RoutingPreview{Profile: profile, Model: name, Provider: model.Provider, Destination: provider.Destination, Approval: approval, Pricing: model.Pricing})
			}
		}
	}

	var agents, writePaths, checks, dests []string
	seenWP := map[string]struct{}{}
	seenChk := map[string]struct{}{}
	seenDest := map[string]struct{}{}
	for _, a := range m.Spec.Agents {
		agents = append(agents, a.Name)
		for _, wp := range a.WritePaths {
			if _, ok := seenWP[wp]; !ok {
				seenWP[wp] = struct{}{}
				writePaths = append(writePaths, wp)
			}
		}
		for _, c := range a.Checks {
			if _, ok := seenChk[c]; !ok {
				seenChk[c] = struct{}{}
				checks = append(checks, c)
			}
		}
		if eb, ok := inst.Engines[a.Engine]; ok && eb.ModelDestination != "" {
			if _, ok := seenDest[eb.ModelDestination]; !ok {
				seenDest[eb.ModelDestination] = struct{}{}
				dests = append(dests, eb.ModelDestination)
			}
		}
	}
	sort.Strings(agents)
	sort.Strings(writePaths)
	sort.Strings(checks)
	sort.Strings(dests)

	seedObj := struct {
		RepoID           string   `json:"repoId"`
		BaseRev          string   `json:"baseRev"`
		ConfigDigest     string   `json:"configDigest"`
		ActiveGeneration int      `json:"activeGeneration"`
		Checks           []string `json:"checks"`
		WritePaths       []string `json:"writePaths"`
		Blockers         []string `json:"blockers"`
	}{
		RepoID:           repoID,
		BaseRev:          baseRev,
		ConfigDigest:     cfgDigest,
		ActiveGeneration: activeGen,
		Checks:           checks,
		WritePaths:       writePaths,
		Blockers:         blockers,
	}
	seedBytes, _ := json.Marshal(seedObj)
	planSum := sha256.Sum256(seedBytes)

	return PlanProposal{
		RoutingDigest: routingDigest, Routes: routes,
		PlanID:            "plan_" + hex.EncodeToString(planSum[:8]),
		RepoID:            repoID,
		BaseRev:           baseRev,
		ConfigDigest:      cfgDigest,
		ActiveGeneration:  activeGen,
		NextGeneration:    activeGen + 1,
		Agents:            agents,
		WritePaths:        writePaths,
		Checks:            checks,
		ModelDestinations: dests,
		Blockers:          blockers,
		Ready:             len(blockers) == 0,
	}
}

// ScopedContextBytes estimates prompt source size from the committed tree.
func ScopedContextBytes(ctx context.Context, root, base string, allowed, protected []string) (int64, error) {
	raw, err := runSafeGitBytes(ctx, root, "ls-tree", "-r", "-l", "-z", base, "--")
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range bytes.Split(raw, []byte{0}) {
		meta, path, ok := strings.Cut(string(entry), "\t")
		if !ok || !policy.IsPathAllowed(path, allowed, protected) {
			continue
		}
		hidden := false
		for _, segment := range strings.Split(path, "/") {
			if strings.HasPrefix(segment, ".") {
				hidden = true
				break
			}
		}
		if hidden {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		size, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil {
			return 0, err
		}
		if size > 32<<10 || total+size > 128<<10 {
			return 0, core.ResourceLimit("routing_source_limit", "scoped source exceeds the bounded inference payload")
		}
		total += size + int64(len(path)) + 16
	}
	return total, nil
}
