package runtime

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestCrossEngineCheckpointResumeT19(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)
	homeDir := filepath.Join(t.TempDir(), "home")

	// Installation defines TWO distinct engines: primary engine-a (saved investigation) and secondary engine-b (resumes!).
	adapterPath := filepath.Join(root, "tests", "testdata", "adapters", "fixture-agent.py")
	cfg := `version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    env:
      MAINTAINER_FIXTURE_MODE: "unreproduced-fix"
  engine-b:
    adapterType: executable
    command: ["python3", "` + adapterPath + `"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
    env:
      MAINTAINER_FIXTURE_MODE: "fix-orders"
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
trustedActors:
  - "local:shiva"
`
	_ = os.MkdirAll(homeDir, 0o700)
	_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(cfg), 0o600)

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	rep, err := svc.Init(ctx, repoDir, "", false)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Create a task whose first engine saved an investigation checkpoint and then stopped/paused.
	chk := TaskCheckpoint{
		Step:          "investigated",
		BaseRev:       rep.BaseRev,
		Findings:      "Reproduced pagination off-by-one when total % page_size == 0",
		EngineHistory: []string{"local-worker"},
		NextAction:    "implement",
	}
	chkJSON, _ := json.Marshal(chk)
	grant := state.GrantRecord{
		GrantID: "g_resume", RepoID: rep.RepoID, CanonicalKey: "local:resume-142", Actor: "local:shiva",
		SourceKind: "file", IssueSnapshot: "Fix exact 100 order pagination",
		AllowedPaths: []string{"src/orders", "tests/orders"}, Permissions: []string{"implement", "verify", "export"},
		MaxSeconds: 900, MaxAttempts: 3, MaxRevisions: 5,
		ExpiresAt: time.Now().UTC().Add(time.Hour), Validity: core.GrantActive, PolicyRev: "1",
	}
	task := state.TaskRecord{
		TaskID: "t_resume_1", CanonicalKey: "local:resume-142", RepoID: rep.RepoID,
		AgentName: rep.CandidateManifest.Spec.Agents[0].Name, SourceKind: "file",
		ObjectiveSnapshot: "Fix exact 100 order pagination", State: core.TaskPaused,
		GrantID: "g_resume", BaseRev: rep.BaseRev, Version: 1, CheckpointJSON: string(chkJSON),
	}
	if _, _, err := svc.store.CreateOrGetTaskWithGrant(ctx, task, grant); err != nil {
		t.Fatalf("CreateOrGetTaskWithGrant: %v", err)
	}

	// Resume on a DIFFERENT engine ("engine-b") without any private session from local-worker (R19, T19).
	res, err := svc.ResumeTask(ctx, ResumeInput{
		RepoRoot:       repoDir,
		TaskID:         "t_resume_1",
		OverrideEngine: "engine-b",
		Actor:          "local:shiva",
	})
	if err != nil {
		t.Fatalf("ResumeTask: %v", err)
	}
	if res.Evidence.Grade != core.GradeV3 || res.Evidence.Disposition != core.DispositionReady {
		t.Fatalf("expected V3 ready after cross-engine resume, got %+v", res.Evidence)
	}
	if !strings.Contains(res.Task.CheckpointJSON, "local-worker") || !strings.Contains(res.Task.CheckpointJSON, "engine-b") {
		t.Fatalf("expected checkpoint to preserve both engines in history: %s", res.Task.CheckpointJSON)
	}

	// Revoked grant blocks ResumeTask on a paused task (T19 recheck authority).
	grant2 := grant
	grant2.GrantID = "g_resume_2"
	grant2.CanonicalKey = "local:resume-143"
	task2 := task
	task2.TaskID = "t_resume_2"
	task2.CanonicalKey = "local:resume-143"
	task2.GrantID = "g_resume_2"
	if _, _, err := svc.store.CreateOrGetTaskWithGrant(ctx, task2, grant2); err != nil {
		t.Fatalf("CreateOrGetTaskWithGrant task2: %v", err)
	}
	_ = svc.store.UpdateGrantValidity(ctx, "g_resume_2", core.GrantRevoked)
	if _, err := svc.ResumeTask(ctx, ResumeInput{RepoRoot: repoDir, TaskID: "t_resume_2", OverrideEngine: "engine-b"}); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied on revoked grant resume, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
