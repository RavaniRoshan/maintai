package evidence

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func TestCounterfactualVerifyGoFixtureV3(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "calc-go")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-go")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	_ = os.WriteFile(filepath.Join(ws.WorkDir, "calc.go"), []byte(`package calcgo

func Clamp(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(ws.WorkDir, "calc_regression_test.go"), []byte(`package calcgo

import "testing"

func TestClampExactMaxBoundary(t *testing.T) {
	if got := Clamp(10, 0, 10); got != 10 {
		t.Fatalf("Clamp(10, 0, 10) = %d, want 10", got)
	}
}
`), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"calc.go", "calc_regression_test.go"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:      v,
		StateDir:       stateDir,
		RepoRoot:       repoDir,
		TaskID:         "t_go",
		RunID:          "r_go",
		BaseRev:        base,
		Candidate:      diffRes,
		SandboxBackend: "bwrap",
		Checks: map[string]policy.CheckBinding{
			"go-unit": {Argv: []string{"go", "test", "./..."}, Workdir: ".", Timeout: 60, Kind: "gotest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate go: %v", err)
	}
	if ev.BaseWitness != core.BaseExpectedFailure || ev.CandidateWitness != core.CandidatePass || ev.Grade != core.GradeV3 || ev.Disposition != core.DispositionReady {
		t.Fatalf("expected Go V3 ready, got %+v", ev)
	}
}

func TestCounterfactualVerifyNodeFixtureV3(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	ctx := context.Background()
	v, _ := policy.NewEmbeddedValidator()
	repoDir, base := setupGitFixture(t, "calc-node")
	stateDir := t.TempDir()

	ws, err := workspace.PrepareSandboxWorkspace(ctx, stateDir, repoDir, base, "cand-node")
	if err != nil {
		t.Fatalf("PrepareSandboxWorkspace: %v", err)
	}
	defer ws.Cleanup()

	_ = os.WriteFile(filepath.Join(ws.WorkDir, "src", "calc.js"), []byte(`export function sliceLastPage(items, limit) {
  return items.slice(0, limit);
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(ws.WorkDir, "test", "calc_regression.test.js"), []byte(`import test from 'node:test';
import assert from 'node:assert/strict';
import { sliceLastPage } from '../src/calc.js';

test('exact limit keeps last element', () => {
  assert.deepEqual(sliceLastPage([1, 2, 3], 3), [1, 2, 3]);
});
`), 0o644)

	diffRes, err := workspace.CollectDiff(ctx, ws, []string{"src", "test"}, policy.DefaultProtectedPaths)
	if err != nil {
		t.Fatalf("CollectDiff: %v", err)
	}

	ev, err := VerifyCandidate(ctx, VerifyInput{
		Validator:        v,
		StateDir:         stateDir,
		RepoRoot:         repoDir,
		TaskID:           "t_node",
		RunID:            "r_node",
		BaseRev:          base,
		Candidate:        diffRes,
		SandboxBackend:   "bwrap",
		TestPathPrefixes: []string{"test"},
		Checks: map[string]policy.CheckBinding{
			"node-unit": {Argv: []string{"node", "--test"}, Workdir: ".", Timeout: 30, Kind: "nodetest"},
		},
		ReadyMinimum: core.GradeV3,
		AllowDraft:   true,
	})
	if err != nil {
		t.Fatalf("VerifyCandidate node: %v", err)
	}
	if !strings.Contains(ev.WitnessRef, "witness-") || ev.BaseWitness != core.BaseExpectedFailure || ev.CandidateWitness != core.CandidatePass || ev.Grade != core.GradeV3 || ev.Disposition != core.DispositionReady {
		t.Fatalf("expected Node V3 ready, got %+v", ev)
	}
}
