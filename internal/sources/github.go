package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// GitHubIssue represents a bounded issue snapshot retrieved from GitHub.
type GitHubIssue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Author    string    `json:"author"`
	State     string    `json:"state"`
	Labels    []string  `json:"labels"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GitHubIssueEvent represents an issue timeline/assignment event from GitHub REST polling (§17).
type GitHubIssueEvent struct {
	EventID     string    `json:"eventId"`
	IssueNumber int       `json:"issueNumber"`
	Event       string    `json:"event"` // "opened", "labeled", "unlabeled", "closed", "reopened"
	Label       string    `json:"label"`
	Actor       string    `json:"actor"`
	CreatedAt   time.Time `json:"createdAt"`
}

// GitHubSourceClient abstracts GitHub issue & event polling for live and test environments.
type GitHubSourceClient interface {
	ListIssueEvents(ctx context.Context, repoSlug, etag string) ([]GitHubIssueEvent, string, error)
	GetIssue(ctx context.Context, repoSlug string, number int) (GitHubIssue, error)
}

// HTTPGitHubClient implements conditional polling against GitHub REST v3.
type HTTPGitHubClient struct {
	baseURL     string
	token       string
	tokenSource func(context.Context) (string, error)
	httpClient  *http.Client
}

// NewHTTPGitHubClient creates an authenticated GitHub REST intake client.
func NewHTTPGitHubClient(baseURL, token string, client *http.Client) *HTTPGitHubClient {
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &HTTPGitHubClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      token,
		httpClient: client,
	}
}

// NewHTTPGitHubClientWithTokenSource creates a GitHub REST intake client backed by short-lived token rotation.
func NewHTTPGitHubClientWithTokenSource(baseURL string, source func(context.Context) (string, error), client *http.Client) *HTTPGitHubClient {
	c := NewHTTPGitHubClient(baseURL, "", client)
	c.tokenSource = source
	return c
}

func (c *HTTPGitHubClient) resolveToken(ctx context.Context) (string, error) {
	if c.tokenSource != nil {
		return c.tokenSource(ctx)
	}
	return c.token, nil
}

func (c *HTTPGitHubClient) ListIssueEvents(ctx context.Context, repoSlug, etag string) ([]GitHubIssueEvent, string, error) {
	url := fmt.Sprintf("%s/repos/%s/issues/events", c.baseURL, repoSlug)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	tok, err := c.resolveToken(ctx)
	if err != nil {
		return nil, "", err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, nil
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, "", core.AuthDenied("github_token_invalid", fmt.Sprintf("github events API denied credentials (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("github events API returned HTTP %d", resp.StatusCode)
	}

	var raw []struct {
		ID        int64     `json:"id"`
		Event     string    `json:"event"`
		CreatedAt time.Time `json:"created_at"`
		Actor     struct {
			Login string `json:"login"`
		} `json:"actor"`
		Label *struct {
			Name string `json:"name"`
		} `json:"label"`
		Issue *struct {
			Number int `json:"number"`
		} `json:"issue"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, "", err
	}
	out := make([]GitHubIssueEvent, 0, len(raw))
	for _, r := range raw {
		num := 0
		if r.Issue != nil {
			num = r.Issue.Number
		}
		lbl := ""
		if r.Label != nil {
			lbl = r.Label.Name
		}
		out = append(out, GitHubIssueEvent{
			EventID:     fmt.Sprintf("%d", r.ID),
			IssueNumber: num,
			Event:       r.Event,
			Label:       lbl,
			Actor:       "gh:" + r.Actor.Login,
			CreatedAt:   r.CreatedAt.UTC(),
		})
	}
	return out, resp.Header.Get("ETag"), nil
}

func (c *HTTPGitHubClient) GetIssue(ctx context.Context, repoSlug string, number int) (GitHubIssue, error) {
	url := fmt.Sprintf("%s/repos/%s/issues/%d", c.baseURL, repoSlug, number)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return GitHubIssue{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	tok, err := c.resolveToken(ctx)
	if err != nil {
		return GitHubIssue{}, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return GitHubIssue{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return GitHubIssue{}, core.AuthDenied("github_token_invalid", fmt.Sprintf("github issue API denied credentials (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return GitHubIssue{}, fmt.Errorf("github issue API returned HTTP %d", resp.StatusCode)
	}
	var raw struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		State     string    `json:"state"`
		UpdatedAt time.Time `json:"updated_at"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return GitHubIssue{}, err
	}
	labels := make([]string, 0, len(raw.Labels))
	for _, l := range raw.Labels {
		labels = append(labels, l.Name)
	}
	return GitHubIssue{
		Number:    raw.Number,
		Title:     raw.Title,
		Body:      raw.Body,
		Author:    "gh:" + raw.User.Login,
		State:     raw.State,
		Labels:    labels,
		UpdatedAt: raw.UpdatedAt.UTC(),
	}, nil
}

// GitHubPollInput configures one bounded poll cycle (§17, B12).
type GitHubPollInput struct {
	RepoID              string
	RepoSlug            string
	BaseRev             string
	Policy              policy.EffectivePolicy
	ActivationWatermark time.Time
	MaxTriagePerDay     int
}

// GitHubPollSummary summarizes tasks created/updated and ignored/deduplicated events.
type GitHubPollSummary struct {
	TriageTasks     int
	AuthorizedTasks int
	RevokedGrants   int
	IgnoredEvents   int
}

// ProcessGitHubPoll processes GitHub events idempotently, enforcing watermark, actor trust,
// bounded untrusted triage (R05), and immediate revocation on label removal (R06, T05, T06, T08).
func ProcessGitHubPoll(ctx context.Context, st *state.Store, clk core.Clock, client GitHubSourceClient, in GitHubPollInput) (GitHubPollSummary, error) {
	if st == nil || client == nil {
		return GitHubPollSummary{}, core.InvalidInput("missing_poll_deps", "store and GitHub client are required")
	}
	if clk == nil {
		clk = core.RealClock{}
	}
	if in.MaxTriagePerDay <= 0 {
		in.MaxTriagePerDay = 10
	}

	etagKey := "github_etag:" + in.RepoID
	etag, _ := st.GetCursor(ctx, etagKey)
	events, nextETag, err := client.ListIssueEvents(ctx, in.RepoSlug, etag)
	if err != nil {
		var ce *core.Error
		if errors.As(err, &ce) {
			return GitHubPollSummary{}, err
		}
		return GitHubPollSummary{}, core.Uncertain("github_poll_failed", err.Error())
	}

	var sum GitHubPollSummary
	sourceID := "github:" + in.RepoSlug

	for _, ev := range events {
		if !in.ActivationWatermark.IsZero() && ev.CreatedAt.Before(in.ActivationWatermark) {
			sum.IgnoredEvents++
			continue
		}

		logicalKey := fmt.Sprintf("%s:%d:%s:%s", ev.EventID, ev.IssueNumber, ev.Event, ev.Label)
		seen, err := st.HasEvent(ctx, sourceID, logicalKey)
		if err != nil {
			return sum, err
		}
		if seen {
			continue
		}

		canonicalKey := fmt.Sprintf("github:%s#%d", in.RepoSlug, ev.IssueNumber)
		isTrusted := containsStr(in.Policy.TrustedActors, ev.Actor)

		switch {
		case ev.Event == "opened":
			if sum.TriageTasks >= in.MaxTriagePerDay {
				sum.IgnoredEvents++
			} else {
				iss, err := client.GetIssue(ctx, in.RepoSlug, ev.IssueNumber)
				if err != nil {
					return sum, err
				}
				snapshot := formatIssueSnapshot(iss)
				grant := state.GrantRecord{
					GrantID:       "g_" + uuid.NewString()[:10],
					RepoID:        in.RepoID,
					CanonicalKey:  canonicalKey,
					Actor:         ev.Actor,
					SourceKind:    "github-triage",
					IssueSnapshot: snapshot,
					AllowedPaths:  []string{}, // Investigate only; zero write paths!
					Permissions:   []string{"investigate"},
					MaxSeconds:    minInt(in.Policy.Limits.TaskSeconds, 300),
					MaxAttempts:   1,
					MaxRevisions:  0,
					ExpiresAt:     clk.Now().UTC().Add(24 * time.Hour),
					Validity:      core.GrantActive,
					PolicyRev:     "1",
				}
				task := state.TaskRecord{
					TaskID:            taskIDFor(canonicalKey),
					CanonicalKey:      canonicalKey,
					RepoID:            in.RepoID,
					AgentName:         in.Policy.Agent.Name,
					SourceKind:        "github",
					ObjectiveSnapshot: snapshot,
					State:             core.TaskInvestigating,
					GrantID:           grant.GrantID,
					BaseRev:           in.BaseRev,
					Version:           1,
					CheckpointJSON:    `{"step":"investigating","triageOnly":true}`,
				}
				if _, created, err := st.CreateOrGetTaskWithGrant(ctx, task, grant); err != nil {
					return sum, err
				} else if created {
					sum.TriageTasks++
				}
			}

		case ev.Event == "labeled" && (ev.Label == "maintainer:fix" || ev.Label == "maintainer:investigate"):
			if !isTrusted {
				// Untrusted actor applying label grants nothing (R06, T06).
				sum.IgnoredEvents++
			} else {
				iss, err := client.GetIssue(ctx, in.RepoSlug, ev.IssueNumber)
				if err != nil {
					return sum, err
				}
				_, created, upgraded, err := IngestGitHubIssueTask(ctx, st, clk, in.RepoSlug, in.RepoID, in.BaseRev, ev.Actor, in.Policy, iss, ev.Label)
				if err != nil {
					return sum, err
				}
				if created || upgraded {
					sum.AuthorizedTasks++
				}
			}

		case ev.Event == "unlabeled" && ev.Label == "maintainer:fix":
			if !isTrusted {
				sum.IgnoredEvents++
			} else {
				tasks, err := st.ListTasks(ctx, in.RepoID, 200)
				if err != nil {
					return sum, err
				}
				for _, t := range tasks {
					if t.CanonicalKey == canonicalKey && t.State != core.TaskTerminal {
						if err := st.UpdateGrantValidity(ctx, t.GrantID, core.GrantRevoked); err == nil {
							_ = st.UpdateTaskState(ctx, t.TaskID, t.Version, core.TaskPaused, `{"step":"paused","reason":"label_revoked"}`)
							sum.RevokedGrants++
						}
					}
				}
			}

		default:
			sum.IgnoredEvents++
		}

		// Persist processed event only after handling succeeds so transient API errors retry cleanly.
		if _, err := st.RecordEventIfNew(ctx, state.EventRecord{
			EventID:    "ev_" + uuid.NewString()[:10],
			SourceID:   sourceID,
			LogicalKey: logicalKey,
			PayloadRef: fmt.Sprintf("issue#%d", ev.IssueNumber),
			Status:     "processed",
		}); err != nil {
			return sum, err
		}
	}

	if nextETag != "" {
		_ = st.SetCursor(ctx, etagKey, nextETag)
	}
	return sum, nil
}

// IngestGitHubIssueTask canonically creates or upgrades a bounded task + durable grant for a GitHub issue (§17).
func IngestGitHubIssueTask(
	ctx context.Context,
	st *state.Store,
	clk core.Clock,
	repoSlug, repoID, baseRev, actor string,
	pol policy.EffectivePolicy,
	iss GitHubIssue,
	triggerLabel string,
) (state.TaskRecord, bool, bool, error) {
	if clk == nil {
		clk = core.RealClock{}
	}
	canonicalKey := fmt.Sprintf("github:%s#%d", repoSlug, iss.Number)
	snapshot := formatIssueSnapshot(iss)
	allowedPaths := pol.WritePaths
	perms := []string{"investigate", "implement", "verify", "publish"}
	nextState := core.TaskAuthorized
	if triggerLabel == "maintainer:investigate" {
		allowedPaths = []string{}
		perms = []string{"investigate"}
		nextState = core.TaskInvestigating
	}
	grant := state.GrantRecord{
		GrantID:       "g_" + uuid.NewString()[:10],
		RepoID:        repoID,
		CanonicalKey:  canonicalKey,
		Actor:         actor,
		SourceKind:    "github",
		IssueSnapshot: snapshot,
		AllowedPaths:  allowedPaths,
		Permissions:   perms,
		MaxSeconds:    pol.Limits.TaskSeconds,
		MaxAttempts:   pol.Limits.MaxAttempts,
		MaxRevisions:  pol.Limits.MaxRevisions,
		ExpiresAt:     clk.Now().UTC().Add(7 * 24 * time.Hour),
		Validity:      core.GrantActive,
		PolicyRev:     "1",
	}
	task := state.TaskRecord{
		TaskID:            taskIDFor(canonicalKey),
		CanonicalKey:      canonicalKey,
		RepoID:            repoID,
		AgentName:         pol.Agent.Name,
		SourceKind:        "github",
		ObjectiveSnapshot: snapshot,
		State:             nextState,
		GrantID:           grant.GrantID,
		BaseRev:           baseRev,
		Version:           1,
		CheckpointJSON:    fmt.Sprintf(`{"step":"authorized","label":%q}`, triggerLabel),
	}
	existingTask, created, err := st.CreateOrGetTaskWithGrant(ctx, task, grant)
	if err != nil {
		return state.TaskRecord{}, false, false, err
	}
	if !created && (existingTask.State == core.TaskInvestigating || existingTask.State == core.TaskWaiting) && nextState == core.TaskAuthorized {
		updated, err := st.UpgradeTaskGrant(ctx, existingTask.TaskID, existingTask.Version, grant, nextState, `{"step":"authorized","upgradedFromTriage":true}`)
		if err != nil {
			return existingTask, false, false, err
		}
		return updated, false, true, nil
	}
	return existingTask, created, false, nil
}

// EvaluateAutoFixEligibility enforces machine-checkable deterministic rules for auto-confirmed agents (R07, T07).
func EvaluateAutoFixEligibility(inst policy.InstallationConfig, agent core.AgentSpec, candidatePaths, issueLabels []string, hasReproduction bool) bool {
	if agent.Authorization != "auto-confirmed" || !inst.AllowAutoConfirm {
		return false
	}
	if len(candidatePaths) == 0 || len(inst.AutoFixRules) == 0 {
		return false
	}
	for _, rule := range inst.AutoFixRules {
		if rule.RequireReproduction && !hasReproduction {
			continue
		}
		if len(rule.RequiredLabels) > 0 && !containsAll(issueLabels, rule.RequiredLabels) {
			continue
		}
		if allPathsCovered(candidatePaths, rule.AllowedPaths) && allPathsCovered(candidatePaths, agent.WritePaths) {
			return true
		}
	}
	return false
}

func formatIssueSnapshot(iss GitHubIssue) string {
	txt := fmt.Sprintf("Issue #%d: %s\n\n%s", iss.Number, iss.Title, iss.Body)
	if len(txt) > 4000 {
		txt = txt[:4000]
	}
	return core.Redact(txt)
}

func taskIDFor(canonicalKey string) string {
	sum := sha256.Sum256([]byte(canonicalKey))
	return "t_" + hex.EncodeToString(sum[:6]) + "_" + uuid.NewString()[:4]
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func containsAll(haystack, needles []string) bool {
	for _, n := range needles {
		if !containsStr(haystack, n) {
			return false
		}
	}
	return true
}

func allPathsCovered(paths, allowPrefixes []string) bool {
	for _, p := range paths {
		if !policy.IsPathAllowed(p, allowPrefixes, policy.DefaultProtectedPaths) {
			return false
		}
	}
	return true
}

func minInt(a, b int) int {
	if a <= 0 || b < a {
		return b
	}
	return a
}
