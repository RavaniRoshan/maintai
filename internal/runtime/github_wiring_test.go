package runtime

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/sources"
)

func TestApplyRegistersCronScheduleAndSolveNumericGitHubIssue(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap unavailable")
	}
	ctx := context.Background()
	root := repoRoot(t)
	repoDir := initOrdersFixtureRepo(t)

	// Commit .maintainer/maintainer.yaml enabling GitHub source + UTC cron schedule.
	mDir := filepath.Join(repoDir, ".maintainer")
	_ = os.MkdirAll(mDir, 0o755)
	manifest := `apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: daemon
  source: github
  agents:
    - name: orders
      engine: local-worker
      instructions: Repair order pagination with regression tests.
      writePaths: [src/orders, tests/orders]
      triggers: [manual, issue, label, schedule]
      scheduleUTC: "*/15 * * * *"
      authorization: trusted
      checks: [unit-tests]
      limits:
        taskSeconds: 900
        maxAttempts: 2
        maxRevisions: 5
        maxParallel: 1
  verification:
    readyMinimum: V3
    allowDraft: true
  memory:
    observations: scoped
    skills: approved
`
	if err := os.WriteFile(filepath.Join(mDir, "maintainer.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write maintainer.yaml: %v", err)
	}
	gitCmd := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitCmd("add", ".maintainer/maintainer.yaml")
	gitCmd("commit", "-m", "add maintainer github manifest with scheduleUTC")
	gitCmd("remote", "add", "origin", "https://github.com/org/orders.git")

	homeDir := filepath.Join(t.TempDir(), "home")
	writeTestInstallationConfig(t, homeDir, root, "fix-orders")

	svc, err := NewService(ctx, homeDir, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	applyRes, err := svc.Apply(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	scheds, err := svc.Store().ListSchedules(ctx, applyRes.RepoID)
	if err != nil || len(scheds) != 1 || scheds[0].CronExpr != "*/15 * * * *" || scheds[0].NextRunAt == "" {
		t.Fatalf("expected Apply to register cron scheduleUTC, got %+v err=%v", scheds, err)
	}

	// Serve mock GitHub issue + pulls endpoint on loopback httptest.Server (no external calls!).
	var prCreated bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/repos/org/orders/issues/142" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 142,
				"title":  "Pagination drops last order when exact multiple of page_size",
				"body":   "paginate_orders(orders, page=1, page_size=100) drops item 100",
				"state":  "open",
				"user":   map[string]any{"login": "shiva"},
			})
		case r.URL.Path == "/repos/org/orders/pulls" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.URL.Path == "/repos/org/orders/pulls" && r.Method == "POST":
			prCreated = true
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 901})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc.SetGitHubClients(
		sources.NewHTTPGitHubClient(srv.URL, "ghp_test1234567890abcdef", srv.Client()),
		delivery.NewHTTPGitHubPRClient(srv.URL, "ghp_test1234567890abcdef", srv.Client()),
		"org/orders",
	)

	res, err := svc.Solve(ctx, SolveInput{
		RepoRoot:   repoDir,
		Actor:      "local:shiva",
		BareTarget: "142",
	})
	if err != nil {
		t.Fatalf("Solve 142 failed: %v", err)
	}
	if res.Evidence.Grade != core.GradeV3 || !strings.Contains(res.Task.CanonicalKey, "org/orders#142") {
		t.Fatalf("expected V3 for github:org/orders#142, got task=%+v ev=%+v", res.Task, res.Evidence)
	}
	if res.Task.State != core.TaskInReview {
		t.Fatalf("published PR should keep task in review, got %s", res.Task.State)
	}
	if !prCreated || !strings.Contains(res.Task.RemoteMarker, "901") {
		t.Fatalf("expected guarded PR publication #901 recorded in RemoteMarker, prCreated=%t marker=%q", prCreated, res.Task.RemoteMarker)
	}
}

func TestParseGitHubSlugRequiresExactHostAndRepository(t *testing.T) {
	cases := map[string]string{
		"https://github.com/org/orders.git":              "org/orders",
		"git@github.com:org/orders.git":                  "org/orders",
		"ssh://git@github.com/org/orders.git":            "org/orders",
		"https://example.test/github.com/org/orders.git": "",
		"https://github.com.example.test/org/orders.git": "",
		"git@github.com:org/orders/extra":                "",
	}
	for remote, want := range cases {
		if got := parseGitHubSlug(remote); got != want {
			t.Errorf("origin %s gives %q, want %q", remote, got, want)
		}
	}
}

func TestResolveGitHubConfigUsesAppTokenProvider(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "sandbox-app.pem")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatalf("WriteFile key: %v", err)
	}

	var minted, polled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/org/sandbox-orders/installation":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7711})
		case "/app/installations/7711/access_tokens":
			minted = true
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_app_wired_tok", "expires_at": "2099-01-01T00:00:00Z"})
		case "/repos/org/sandbox-orders/issues/events":
			if r.Header.Get("Authorization") != "Bearer ghs_app_wired_tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			polled = true
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("MAINTAINER_GITHUB_API_URL", srv.URL)
	t.Setenv("MAINTAINER_GITHUB_REPO", "org/sandbox-orders")
	t.Setenv("MAINTAINER_GITHUB_APP_ID", "5511")
	t.Setenv("MAINTAINER_GITHUB_APP_KEY_FILE", keyPath)

	svc, err := NewService(context.Background(), t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	gh, pr, slug := svc.resolveGitHubConfig(context.Background(), "")
	if slug != "org/sandbox-orders" || gh == nil || pr == nil {
		t.Fatalf("expected resolved App clients for org/sandbox-orders, got slug=%q gh=%v pr=%v", slug, gh, pr)
	}
	if _, _, err := gh.ListIssueEvents(context.Background(), slug, ""); err != nil {
		t.Fatalf("ListIssueEvents via App provider failed: %v", err)
	}
	if !minted || !polled {
		t.Fatalf("expected App token minting and authenticated poll, got minted=%v polled=%v", minted, polled)
	}
}
