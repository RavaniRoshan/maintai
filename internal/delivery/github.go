package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// RemotePRClient abstracts GitHub branch/PR operations so B10 timeout/reconciliation tests never hit live GitHub.
type RemotePRClient interface {
	FindPRByMarker(ctx context.Context, repo, headBranch, taskMarker string) (prNumber int, found bool, err error)
	CreatePR(ctx context.Context, repo, headBranch, baseBranch, title, body string, draft bool) (prNumber int, err error)
}

// PublishPRInput defines guarded GitHub PR publication parameters (§22).
type PublishPRInput struct {
	Repo          string
	HeadBranch    string
	BaseBranch    string
	Task          state.TaskRecord
	Evidence      core.VerificationEvidence
	Title         string
	Body          string
	ExpectedDraft bool
}

// PublishPRResult records the reconciled or created PR number and outbox state.
type PublishPRResult struct {
	OutboxID string `json:"outboxId"`
	PRNumber int    `json:"prNumber"`
	Draft    bool   `json:"draft"`
	Reused   bool   `json:"reused"`
}

var ErrRemoteTimeout = errors.New("remote request timed out")

// PublishGuardedPR enforces V3/draft policy, writes an outbox intent prior to remote I/O,
// reconciles by task marker before creation, and surfaces uncertain timeouts safely (§22, B10, T18).
func PublishGuardedPR(ctx context.Context, st *state.Store, client RemotePRClient, in PublishPRInput) (PublishPRResult, error) {
	if client == nil {
		return PublishPRResult{}, core.MissingCapability("github_client_unconfigured", "GitHub publisher is not configured")
	}
	if in.Evidence.Disposition == core.DispositionBlocked {
		return PublishPRResult{}, core.Blocked("cannot_publish_blocked", "blocked evidence cannot create a pull request")
	}
	isDraft := in.ExpectedDraft || in.Evidence.Disposition == core.DispositionDraft
	if !isDraft && in.Evidence.Grade != core.GradeV3 && in.Evidence.Grade != core.GradeV4 {
		return PublishPRResult{}, core.Blocked("v3_required_for_ready_pr", "ready pull request requires V3 or V4 evidence")
	}

	sideEffectKey := fmt.Sprintf("%s:pr:%s:%s", in.Task.TaskID, in.Evidence.CandidateTree, in.HeadBranch)
	ob, _, err := st.CreateOrGetOutbox(ctx, state.OutboxRecord{
		OutboxID:      "ob_" + uuid.NewString()[:10],
		SideEffectKey: sideEffectKey,
		TaskID:        in.Task.TaskID,
		Operation:     "publish-pr",
		CandidateTree: in.Evidence.CandidateTree,
		Target:        in.Repo + ":" + in.HeadBranch,
		Status:        "pending",
	})
	if err != nil {
		return PublishPRResult{}, err
	}
	if ob.Status == "completed" && ob.ResultJSON != "" && ob.ResultJSON != "{}" {
		var prev PublishPRResult
		if json.Unmarshal([]byte(ob.ResultJSON), &prev) == nil && prev.PRNumber > 0 {
			prev.Reused = true
			return prev, nil
		}
	}

	marker := fmt.Sprintf("<!-- maintainer:task=%s -->", in.Task.TaskID)
	if existing, found, err := client.FindPRByMarker(ctx, in.Repo, in.HeadBranch, marker); err != nil {
		var ce *core.Error
		if errors.As(err, &ce) && ce.ExitCode == core.ExitAuthDenied {
			return PublishPRResult{}, err
		}
		return PublishPRResult{}, core.Uncertain("pr_reconcile_failed", fmt.Sprintf("cannot verify existing remote PR state: %v", err))
	} else if found {
		res := PublishPRResult{OutboxID: ob.OutboxID, PRNumber: existing, Draft: isDraft, Reused: true}
		b, _ := json.Marshal(res)
		_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "completed", string(b))
		return res, nil
	}

	// Only attempt creation if prior intent wasn't left in uncertain state.
	if ob.Status == "uncertain" {
		return PublishPRResult{}, core.Uncertain("pr_state_uncertain", "prior PR creation outcome was uncertain and no matching PR was found yet")
	}

	_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "in-flight", "{}")
	prNum, err := client.CreatePR(ctx, in.Repo, in.HeadBranch, in.BaseBranch, core.Redact(in.Title), core.Redact(in.Body)+"\n\n"+marker, isDraft)
	if err != nil {
		var ce *core.Error
		if errors.As(err, &ce) && ce.ExitCode == core.ExitAuthDenied {
			_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "pending", "{}")
			return PublishPRResult{}, err
		}
		_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "uncertain", "{}")
		return PublishPRResult{}, core.Uncertain("pr_create_uncertain", fmt.Sprintf("PR creation outcome uncertain: %v", err))
	}

	res := PublishPRResult{OutboxID: ob.OutboxID, PRNumber: prNum, Draft: isDraft, Reused: false}
	b, _ := json.Marshal(res)
	_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "completed", string(b))
	return res, nil
}

// HTTPGitHubPRClient implements RemotePRClient and PR status inspection over GitHub REST v3 (§22).
type HTTPGitHubPRClient struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewHTTPGitHubPRClient constructs a GitHub REST v3 pull request client.
func NewHTTPGitHubPRClient(baseURL, token string, client *http.Client) *HTTPGitHubPRClient {
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &HTTPGitHubPRClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		token:      token,
		httpClient: client,
	}
}

func (c *HTTPGitHubPRClient) setHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

func (c *HTTPGitHubPRClient) FindPRByMarker(ctx context.Context, repo, headBranch, taskMarker string) (int, bool, error) {
	owner := ""
	if parts := strings.SplitN(repo, "/", 2); len(parts) == 2 {
		owner = parts[0]
	}
	q := url.Values{}
	q.Set("state", "all")
	if owner != "" && headBranch != "" {
		q.Set("head", owner+":"+headBranch)
	}
	endpoint := fmt.Sprintf("%s/repos/%s/pulls?%s", c.baseURL, repo, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false, err
	}
	c.setHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return 0, false, core.AuthDenied("github_token_invalid", fmt.Sprintf("github pulls API denied credentials (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false, fmt.Errorf("github pulls API returned HTTP %d", resp.StatusCode)
	}
	var pulls []struct {
		Number int    `json:"number"`
		Body   string `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pulls); err != nil {
		return 0, false, err
	}
	for _, p := range pulls {
		if taskMarker == "" || strings.Contains(p.Body, taskMarker) {
			return p.Number, true, nil
		}
	}
	return 0, false, nil
}

func (c *HTTPGitHubPRClient) CreatePR(ctx context.Context, repo, headBranch, baseBranch, title, body string, draft bool) (int, error) {
	payload, _ := json.Marshal(map[string]any{
		"title": title,
		"body":  body,
		"head":  headBranch,
		"base":  baseBranch,
		"draft": draft,
	})
	endpoint := fmt.Sprintf("%s/repos/%s/pulls", c.baseURL, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.setHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return 0, core.AuthDenied("github_token_invalid", fmt.Sprintf("github create PR denied credentials (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("github create PR returned HTTP %d", resp.StatusCode)
	}
	var out struct {
		Number int `json:"number"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	return out.Number, nil
}

// GetPRStatus fetches remote pull request state for R12 lifecycle reconciliation.
func (c *HTTPGitHubPRClient) GetPRStatus(ctx context.Context, repo string, number int) (PRStatus, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d", c.baseURL, repo, number)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return PRStatus{}, err
	}
	c.setHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return PRStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return PRStatus{}, core.AuthDenied("github_token_invalid", fmt.Sprintf("github pull status denied credentials (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PRStatus{}, fmt.Errorf("github pull status returned HTTP %d", resp.StatusCode)
	}
	var raw struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Merged bool   `json:"merged"`
		Draft  bool   `json:"draft"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			SHA string `json:"sha"`
		} `json:"base"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return PRStatus{}, err
	}
	return PRStatus{
		Number:  raw.Number,
		State:   raw.State,
		Merged:  raw.Merged,
		Draft:   raw.Draft,
		HeadSHA: raw.Head.SHA,
		BaseSHA: raw.Base.SHA,
	}, nil
}
