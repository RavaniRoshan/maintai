package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/sources"
	"github.com/RavaniRoshan/maintai/internal/state"
)

type reviewFixtureClient struct {
	status  delivery.PRStatus
	signals []delivery.ReviewSignal
}

func (c *reviewFixtureClient) FindPRByMarker(context.Context, string, string, string) (int, bool, error) {
	return 42, true, nil
}
func (c *reviewFixtureClient) CreatePR(context.Context, string, string, string, string, string, bool) (int, error) {
	return 42, nil
}
func (c *reviewFixtureClient) GetPRStatus(context.Context, string, int) (delivery.PRStatus, error) {
	return c.status, nil
}
func (c *reviewFixtureClient) ReviewSignals(context.Context, string, int, string, []string, []delivery.TrustedCheck) ([]delivery.ReviewSignal, error) {
	return c.signals, nil
}

func TestReviewSignalsPersistOnceAndRejectStaleHead(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "installation.yaml"), []byte("version: 1\nengines: {}\nchecks: {}\ntrustedActors: ['gh:owner']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	base, head := strings.Repeat("b", 40), strings.Repeat("a", 40)
	if err := svc.Store().UpsertRepository(ctx, state.RepositoryRecord{RepoID: "repo", RootPath: home}); err != nil {
		t.Fatal(err)
	}
	checkpoint, _ := json.Marshal(TaskCheckpoint{PRRepo: "org/project", PRBranch: "maintainer/agent/t_review", PRBaseBranch: "main", PRHead: head})
	task := state.TaskRecord{TaskID: "t_review", RepoID: "repo", BaseRev: base, State: core.TaskInReview,
		SourceKind: "github", CanonicalKey: "github:org/project#10", AgentName: "agent", GrantID: "grant", RemoteMarker: "pr#42", CheckpointJSON: string(checkpoint)}
	grant := state.GrantRecord{GrantID: "grant", RepoID: task.RepoID, CanonicalKey: task.CanonicalKey, Actor: "gh:owner",
		AllowedPaths: []string{"src"}, Permissions: []string{"implement", "verify", "publish"}, MaxAttempts: 3, MaxRevisions: 2, Validity: core.GrantActive, ExpiresAt: time.Now().Add(time.Hour)}
	if _, _, err := svc.Store().CreateOrGetTaskWithGrant(ctx, task, grant); err != nil {
		t.Fatal(err)
	}
	client := &reviewFixtureClient{status: delivery.PRStatus{Number: 42, State: "open", BaseSHA: base, HeadSHA: head,
		HeadBranch: "maintainer/agent/t_review", BaseBranch: "main", HeadRepo: "org/project", BaseRepo: "org/project"},
		signals: []delivery.ReviewSignal{{ID: "review:10", Reason: "review-rejection", Actor: "gh:outsider", Paths: []string{"src/f.go"}},
			{ID: "review:11", Reason: "review-rejection", Actor: "gh:owner", Paths: []string{"src/f.go"}, Summary: "Correct the boundary."}}}
	svc.SetGitHubClients(nil, client, "org/project")
	first, err := svc.RefreshReview(ctx, task.TaskID)
	if err != nil || first.PendingReason != "review-rejection" || first.PendingSignal != "review:11" {
		t.Fatalf("first refresh %+v err=%v", first, err)
	}
	repeat, err := svc.RefreshReview(ctx, task.TaskID)
	if err != nil || repeat.Task.Version != first.Task.Version {
		t.Fatalf("duplicate observation changed task %+v err=%v", repeat, err)
	}
	client.status.HeadSHA = strings.Repeat("c", 40)
	stale, err := svc.RefreshReview(ctx, task.TaskID)
	if err != nil || stale.PendingSignal != "" || stale.Task.State != core.TaskWaiting {
		t.Fatalf("stale remote evidence was actionable: %+v err=%v", stale, err)
	}
}

type revisionFixtureRemote struct {
	reviewFixtureClient
	base, head, source string
	prCreated          int
	pushes             int
}

func (c *revisionFixtureRemote) BranchClient() delivery.BranchClient { return c }
func (c *revisionFixtureRemote) DefaultBranch(context.Context, string, string) (string, error) {
	return "main", nil
}
func (c *revisionFixtureRemote) Head(_ context.Context, _, _, ref string) (string, error) {
	if ref == "refs/heads/main" {
		return c.base, nil
	}
	return c.head, nil
}
func (c *revisionFixtureRemote) CompareAndPush(ctx context.Context, dir, _, ref, expected, commit string) error {
	if c.status.HeadBranch == "" {
		c.status.HeadBranch = strings.TrimPrefix(ref, "refs/heads/")
	}
	if expected != c.head || ref != "refs/heads/maintainer/orders/"+c.taskID() {
		return fmt.Errorf("unexpected ref lease %s at %s", ref, expected)
	}
	raw, err := exec.CommandContext(ctx, "git", "--git-dir="+dir, "show", commit+":src/orders/pagination.py").Output()
	if err != nil {
		return err
	}
	c.source = string(raw)
	c.head = commit
	c.status.HeadSHA = commit
	c.pushes++
	return nil
}
func (c *revisionFixtureRemote) taskID() string {
	return strings.TrimPrefix(c.status.HeadBranch, "maintainer/orders/")
}
func (c *revisionFixtureRemote) FindPRByMarker(_ context.Context, _, branch, _ string) (int, bool, error) {
	if c.prCreated != 0 && branch == c.status.HeadBranch {
		return 42, true, nil
	}
	return 0, false, nil
}
func (c *revisionFixtureRemote) CreatePR(_ context.Context, _, branch, _, _, _ string, _ bool) (int, error) {
	c.prCreated++
	c.status.HeadBranch = branch
	return 42, nil
}

func TestTrustedCIFailureRoutesVerifiedRevisionToSamePR(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	repo, home := initOrdersFixtureRepo(t), t.TempDir()
	patch := ordersRoutingPatch(t, repo)
	manifest := `apiVersion: maintainer/v1
kind: Maintainer
metadata: {name: orders}
spec:
  mode: oneshot
  source: github
  agents:
    - name: orders
      engine: local-worker
      instructions: Fix the reported pagination boundary.
      writePaths: [src/orders, tests/orders]
      triggers: [manual]
      authorization: trusted
      checks: [unit-tests]
      limits: {taskSeconds: 900, maxAttempts: 2, maxRevisions: 2, maxParallel: 1}
  verification: {readyMinimum: V3, allowDraft: false}
  memory: {observations: private, skills: approved}
`
	if err := os.Mkdir(filepath.Join(repo, ".maintainer"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".maintainer", "maintainer.yaml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	git("add", ".maintainer/maintainer.yaml")
	git("commit", "-m", "Add review configuration")
	base := git("rev-parse", "HEAD")
	remote := &revisionFixtureRemote{base: base, reviewFixtureClient: reviewFixtureClient{status: delivery.PRStatus{
		Number: 42, State: "open", BaseSHA: base, HeadRepo: "org/orders", BaseRepo: "org/orders", BaseBranch: "main",
	}}}
	// Until the first push binds the branch, the mock observes the requested owned ref.
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/orders/issues/142" {
			fmt.Fprint(w, `{"number":142,"title":"Exact order page","body":"Fix exact page boundary","state":"open"}`)
			return
		}
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		seen = append(seen, request.Model)
		proposal := map[string]any{"patch": patch, "summary": "Initial pagination fix"}
		if request.Model == "revision" {
			proposal = map[string]any{"files": []map[string]string{{"path": "src/orders/pagination.py", "content": remote.source + "\n# Exact page boundaries retain the last order.\n"}}, "summary": "Review revision"}
		}
		content, _ := json.Marshal(proposal)
		_ = json.NewEncoder(w).Encode(map[string]any{"model": request.Model,
			"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}},
			"usage":   map[string]int{"prompt_tokens": 40, "completion_tokens": 30}})
	}))
	defer server.Close()
	writeTestInstallationConfig(t, home, repoRoot(t), "fix-orders")
	f, err := os.OpenFile(filepath.Join(home, "installation.yaml"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("reviewChecks: [{name: approved-ci, appId: 123}]\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`version: 1
providers:
  local: {adapter: openai-compatible, endpointURL: "%s/v1", destination: local, dataClasses: [repository]}
models:
  initial: {provider: local, modelId: initial, capabilities: [structured-output], contextTokens: 32768}
  revision: {provider: local, modelId: revision, capabilities: [structured-output], contextTokens: 32768}
profiles: {first: [initial], revise: [revision]}
routing:
  defaultProfile: first
  escalation:
    maxTotalAttempts: 2
    maxDepth: 1
    tiers:
      - {fromProfile: first, profile: revise, afterAttempts: 1, 'on': [ci-failure]}
privacy: {mode: local-only, allowedProviders: [local]}
`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "model-routing.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(ctx, home, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.SetGitHubClients(sources.NewHTTPGitHubClient(server.URL, "", server.Client()), remote, "org/orders")
	first, err := svc.Solve(ctx, SolveInput{RepoRoot: repo, Actor: "local:shiva", BareTarget: "142"})
	if err != nil || first.Evidence.Grade != core.GradeV3 || first.Task.RemoteMarker != "pr#42" {
		t.Fatalf("initial solve %+v: %v", first, err)
	}
	// A similarly named check from another app cannot request a revision.
	remote.signals = []delivery.ReviewSignal{{ID: "check:6", Reason: "ci-failure", CheckName: "approved-ci", CheckAppID: 456}}
	untrusted, err := svc.RefreshReview(ctx, first.Task.TaskID)
	if err != nil || untrusted.PendingSignal != "" {
		t.Fatalf("untrusted CI triggered review: %+v %v", untrusted, err)
	}
	remote.signals = []delivery.ReviewSignal{{ID: "check:7", Reason: "ci-failure", CheckName: "approved-ci", CheckAppID: 123, Summary: "Boundary check needs review."}}
	previousHead := remote.head
	second, err := svc.ResumeTask(ctx, ResumeInput{TaskID: first.Task.TaskID, Actor: "local:shiva"})
	if err != nil || second.Evidence.Grade != core.GradeV3 || second.Task.RemoteMarker != first.Task.RemoteMarker ||
		remote.prCreated != 1 || remote.pushes != 2 || remote.head == previousHead || !slices.Equal(seen, []string{"initial", "revision"}) {
		t.Fatalf("revision result %+v calls=%v heads=%s/%s pushes=%d creates=%d err=%v", second, seen, previousHead, remote.head, remote.pushes, remote.prCreated, err)
	}
}
