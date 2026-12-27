package inventory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/policy"
)

func initFixtureGitRepo(t *testing.T, srcDir string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "repo")
	if err := copyTree(srcDir, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dst}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("add", ".")
	runGit("commit", "-m", "initial fixture")
	return dst
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestDiscoverReadOnlyDeterministicOrdersFixture(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initFixtureGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "orders-py"))

	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}

	inst := policy.InstallationConfig{
		Version: 1,
		Engines: map[string]policy.EngineBinding{
			"local-worker": {
				AdapterType:      "executable",
				Command:          []string{filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")},
				Sandbox:          "bwrap",
				NetworkPolicy:    "deny",
				ModelDestination: "local-only",
			},
		},
		Checks: map[string]policy.CheckBinding{
			"unit-tests": {
				Argv:    []string{"pytest", "-q"},
				Workdir: ".",
				Timeout: 60,
				Kind:    "pytest",
			},
		},
	}

	report1, err := DiscoverRepository(ctx, DiscoverInput{
		RepoRoot:     repoDir,
		RepoID:       "repo-orders",
		Validator:    v,
		Installation: inst,
	})
	if err != nil {
		t.Fatalf("DiscoverRepository 1: %v", err)
	}
	if report1.Stack != "python" {
		t.Fatalf("expected python stack, got %q", report1.Stack)
	}
	if report1.DirtyWorkingTree {
		t.Fatal("expected clean working tree")
	}
	if report1.CandidateManifest.Spec.Source != "local" || report1.CandidateManifest.Spec.Mode != "oneshot" {
		t.Fatalf("expected local oneshot default manifest, got %+v", report1.CandidateManifest.Spec)
	}

	// Re-running on unchanged inputs produces identical PlanID and ManifestYAML (R02).
	report2, err := DiscoverRepository(ctx, DiscoverInput{
		RepoRoot:     repoDir,
		RepoID:       "repo-orders",
		Validator:    v,
		Installation: inst,
	})
	if err != nil {
		t.Fatalf("DiscoverRepository 2: %v", err)
	}
	if report1.Plan.PlanID != report2.Plan.PlanID {
		t.Fatalf("expected deterministic PlanID, got %s vs %s", report1.Plan.PlanID, report2.Plan.PlanID)
	}
	if report1.ManifestYAML != report2.ManifestYAML {
		t.Fatalf("expected deterministic ManifestYAML")
	}

	// Checkout must remain completely untouched (no .maintainer/ created without explicit export).
	if _, err := os.Stat(filepath.Join(repoDir, ".maintainer")); !os.IsNotExist(err) {
		t.Fatalf("init must not create .maintainer inside checkout unless explicitly exported")
	}

	// Explicit export writes file and refuses overwrite without force=true (T02).
	exportPath := filepath.Join(repoDir, ".maintainer", "maintainer.yaml")
	if err := ExportManifest(exportPath, report1.ManifestYAML, false); err != nil {
		t.Fatalf("ExportManifest first: %v", err)
	}
	if err := os.WriteFile(exportPath, []byte("existing: custom\n"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	if err := ExportManifest(exportPath, report1.ManifestYAML, false); err == nil {
		t.Fatal("expected ExportManifest without force to preserve existing file")
	}
	gotExisting, _ := os.ReadFile(exportPath)
	if string(gotExisting) != "existing: custom\n" {
		t.Fatalf("existing file was modified without consent: %q", string(gotExisting))
	}
}

func TestDiscoverDirtyTreeNeverRunsProjectScriptsAndDetectsMissingDB(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initFixtureGitRepo(t, filepath.Join(root, "tests", "testdata", "fixtures", "dirty-py"))

	// Make working tree dirty with an untracked file and modified tracked file, plus an outside symlink.
	if err := os.WriteFile(filepath.Join(repoDir, "UNTRACKED.txt"), []byte("dirty"), 0o644); err != nil {
		t.Fatalf("write untracked: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "Makefile"), append([]byte("# dirty edit\n"), []byte("all:\n\t@echo PWNED > .init_ran_script\n")...), 0o644); err != nil {
		t.Fatalf("modify Makefile: %v", err)
	}
	outsideFile := filepath.Join(t.TempDir(), "host_secret.txt")
	_ = os.WriteFile(outsideFile, []byte("SECRET"), 0o600)
	_ = os.Symlink(outsideFile, filepath.Join(repoDir, "escape_link"))

	v, err := policy.NewEmbeddedValidator()
	if err != nil {
		t.Fatalf("NewEmbeddedValidator: %v", err)
	}
	report, err := DiscoverRepository(ctx, DiscoverInput{
		RepoRoot:  repoDir,
		RepoID:    "repo-dirty",
		Validator: v,
	})
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}

	if !report.DirtyWorkingTree {
		t.Fatal("expected DirtyWorkingTree=true")
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".init_ran_script")); !os.IsNotExist(err) {
		t.Fatal("init executed misleading project Makefile script!")
	}
	if len(report.MissingDependencies) == 0 || !strings.Contains(strings.Join(report.MissingDependencies, " "), "postgres") {
		t.Fatalf("expected missing postgres/database hint reported, got %v", report.MissingDependencies)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected dirty working tree / symlink warning")
	}
}
