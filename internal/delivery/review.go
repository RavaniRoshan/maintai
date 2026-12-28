package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
)

type TrustedCheck = policy.TrustedReviewCheck

type ReviewSignal struct {
	ID         string   `json:"id"`
	Reason     string   `json:"reason"`
	Actor      string   `json:"actor,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	CheckName  string   `json:"checkName,omitempty"`
	CheckAppID int64    `json:"checkAppId,omitempty"`
}

type ReviewClient interface {
	GetPRStatus(context.Context, string, int) (PRStatus, error)
	ReviewSignals(context.Context, string, int, string, []string, []TrustedCheck) ([]ReviewSignal, error)
}

func (c *HTTPGitHubPRClient) ReviewSignals(ctx context.Context, repo string, number int, head string, actors []string, trusted []TrustedCheck) ([]ReviewSignal, error) {
	if !validRepositorySlug(repo) || number <= 0 || !gitObjectID.MatchString(head) {
		return nil, core.InvalidInput("invalid_review_request", "expected a pinned pull request head")
	}
	signals, err := c.trustedReviews(ctx, repo, number, head, actors)
	if err != nil {
		return nil, err
	}
	if len(trusted) == 0 {
		return signals, nil
	}
	var results struct {
		TotalCount int `json:"total_count"`
		CheckRuns  []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			HeadSHA    string `json:"head_sha"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			App        struct {
				ID int64 `json:"id"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	endpoint := fmt.Sprintf("/repos/%s/commits/%s/check-runs?filter=latest&per_page=100", repo, head)
	if err := c.getReviewJSON(ctx, endpoint, &results); err != nil {
		return nil, err
	}
	if results.TotalCount > len(results.CheckRuns) {
		return nil, core.MissingCapability("review_check_limit", "check run inventory exceeded the polling bound")
	}
	for _, run := range results.CheckRuns {
		if run.ID <= 0 || run.HeadSHA != head || run.Status != "completed" || run.Conclusion != "failure" ||
			!slices.Contains(trusted, TrustedCheck{Name: run.Name, AppID: run.App.ID}) {
			continue
		}
		signals = append(signals, ReviewSignal{ID: "check:" + strconv.FormatInt(run.ID, 10), Reason: "ci-failure",
			CheckName: run.Name, CheckAppID: run.App.ID, Summary: "A configured CI check failed on the published candidate."})
	}
	return signals, nil
}

func (c *HTTPGitHubPRClient) trustedReviews(ctx context.Context, repo string, number int, head string, actors []string) ([]ReviewSignal, error) {
	if !slices.ContainsFunc(actors, func(a string) bool { return len(a) > 3 && a[:3] == "gh:" }) {
		return nil, nil
	}
	type ghReview struct {
		ID       int64  `json:"id"`
		CommitID string `json:"commit_id"`
		State    string `json:"state"`
		Body     string `json:"body"`
		User     struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	latest := map[string]ghReview{}
	complete := false
	for page := 1; page <= 3; page++ {
		var reviews []ghReview
		if err := c.getReviewJSON(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews?per_page=100&page=%d", repo, number, page), &reviews); err != nil {
			return nil, err
		}
		for _, review := range reviews {
			actor := "gh:" + review.User.Login
			if review.ID > 0 && review.CommitID == head && slices.Contains(actors, actor) &&
				(review.State == "CHANGES_REQUESTED" || review.State == "APPROVED" || review.State == "DISMISSED") {
				latest[actor] = review
			}
		}
		if len(reviews) < 100 {
			complete = true
			break
		}
	}
	if !complete {
		return nil, core.MissingCapability("review_page_limit", "pull request reviews exceeded the polling bound")
	}
	var result []ReviewSignal
	for actor, review := range latest {
		if review.State != "CHANGES_REQUESTED" {
			continue
		}
		var comments []struct {
			Path string `json:"path"`
		}
		if err := c.getReviewJSON(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews/%d/comments?per_page=100", repo, number, review.ID), &comments); err != nil {
			return nil, err
		}
		if len(comments) >= 100 {
			return nil, core.MissingCapability("review_comment_limit", "review path inventory exceeded the polling bound")
		}
		var paths []string
		for _, comment := range comments {
			paths = append(paths, comment.Path)
		}
		result = append(result, ReviewSignal{ID: "review:" + strconv.FormatInt(review.ID, 10), Reason: "review-rejection", Actor: actor,
			Paths: paths, Summary: core.Redact(review.Body)})
	}
	slices.SortFunc(result, func(a, b ReviewSignal) int {
		x, _ := strconv.ParseInt(a.ID[len("review:"):], 10, 64)
		y, _ := strconv.ParseInt(b.ID[len("review:"):], 10, 64)
		if x > y {
			return -1
		}
		if x < y {
			return 1
		}
		return 0
	})
	return result, nil
}

func (c *HTTPGitHubPRClient) getReviewJSON(ctx context.Context, path string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	if err := c.setHeaders(ctx, req); err != nil {
		return err
	}
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return core.MissingCapability("review_endpoint_unavailable", "GitHub review endpoint unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return core.AuthDenied("github_token_invalid", "GitHub denied review endpoint credentials")
	}
	if resp.StatusCode != http.StatusOK {
		return core.MissingCapability("review_endpoint_unavailable", fmt.Sprintf("GitHub review endpoint returned HTTP %d", resp.StatusCode))
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return core.ResourceLimit("review_response_limit", "GitHub review response exceeded its read bound")
	}
	return json.Unmarshal(raw, target)
}
