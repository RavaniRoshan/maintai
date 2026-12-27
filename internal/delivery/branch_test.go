package delivery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func TestPublishVerifiedBranchUsesExpectedHeadAndKeepsDefaultUntouched(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	remote, checkout := filepath.Join(dir, "remote.git"), filepath.Join(dir, "checkout")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.test",
			"GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--bare", "-b", "main", remote)
	git("init", "-b", "main", checkout)
	git("-C", checkout, "commit", "--allow-empty", "-m", "base")
	base := git("-C", checkout, "rev-parse", "HEAD")
	git("-C", checkout, "push", remote, "HEAD:refs/heads/main")
	if err := os.WriteFile(filepath.Join(checkout, "file"), []byte("verified candidate"), 0600); err != nil {
		t.Fatal(err)
	}
	git("-C", checkout, "add", "file")
	git("-C", checkout, "commit", "-m", "candidate")
	commit := git("-C", checkout, "rev-parse", "HEAD")
	tree := git("-C", checkout, "rev-parse", "HEAD^{tree}")
	store, err := state.OpenStore(ctx, filepath.Join(dir, "state.db"), filepath.Join(dir, "artifacts"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repository", RootPath: checkout}); err != nil {
		t.Fatal(err)
	}
	task := state.TaskRecord{TaskID: "t_142", RepoID: "repository", AgentName: "orders", GrantID: "grant", CanonicalKey: "github:org/orders#142", BaseRev: base, State: core.TaskPublishing, SourceKind: "github"}
	grant := state.GrantRecord{GrantID: "grant", RepoID: task.RepoID, CanonicalKey: task.CanonicalKey, SourceKind: "github", Validity: core.GrantActive, ExpiresAt: time.Now().Add(time.Hour)}
	if _, _, err := store.CreateOrGetTaskWithGrant(ctx, task, grant); err != nil {
		t.Fatal(err)
	}
	input := PublishBranchInput{Repo: "org/orders", GitDir: filepath.Join(checkout, ".git"), Commit: commit, Task: task,
		Evidence: core.VerificationEvidence{TaskID: task.TaskID, Base: base, CandidateTree: tree, Grade: core.GradeV3, Disposition: core.DispositionReady}, Authorize: func(context.Context) error { return nil }}
	writer := gitBranchClient{localRemote: remote}
	if _, err := PublishVerifiedBranch(ctx, store, writer, input); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishVerifiedBranch(ctx, store, writer, input); err != nil {
		t.Fatalf("reconcile published branch: %v", err)
	}
	const ref = "refs/heads/maintainer/orders/t_142"
	if got := git("--git-dir", remote, "rev-parse", ref); got != commit {
		t.Fatalf("branch points to %s, want %s", got, commit)
	}
	if got := git("--git-dir", remote, "rev-parse", "refs/heads/main"); got != base {
		t.Fatal("default branch changed")
	}
	git("-C", checkout, "commit", "--allow-empty", "-m", "reviewer update")
	human := git("-C", checkout, "rev-parse", "HEAD")
	git("-C", checkout, "push", remote, "HEAD:"+ref)
	if _, err := PublishVerifiedBranch(ctx, store, writer, input); core.ExitCodeOf(err) != core.ExitBlocked {
		t.Fatalf("expected advanced head blocker, got %v", err)
	}
	if got := git("--git-dir", remote, "rev-parse", ref); got != human {
		t.Fatal("overwrote reviewer update")
	}
}
