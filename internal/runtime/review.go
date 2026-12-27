package runtime

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/delivery"
	"github.com/RavaniRoshan/maintai/internal/state"
)

type ReviewResult struct {
	Task          state.TaskRecord `json:"task"`
	PendingSignal string           `json:"pendingSignal,omitempty"`
	PendingReason string           `json:"pendingReason,omitempty"`
}

func (s *Service) RefreshReview(ctx context.Context, id string) (ReviewResult, error) {
	task, err := s.store.GetTask(ctx, id)
	if err != nil {
		return ReviewResult{}, err
	}
	var checkpoint TaskCheckpoint
	if err := json.Unmarshal([]byte(task.CheckpointJSON), &checkpoint); err != nil {
		return ReviewResult{}, err
	}
	if task.State == core.TaskTerminal {
		return ReviewResult{Task: task}, nil
	}
	if checkpoint.PRHead == "" || checkpoint.PRRepo == "" || !strings.HasPrefix(task.RemoteMarker, "pr#") {
		return ReviewResult{}, core.MissingCapability("review_publication_missing", "task has no verified published branch to review")
	}
	number, err := strconv.Atoi(strings.TrimPrefix(task.RemoteMarker, "pr#"))
	if err != nil || number <= 0 {
		return ReviewResult{}, core.InvalidInput("invalid_review_marker", "invalid tracked pull request number")
	}
	repo, err := s.store.GetRepository(ctx, task.RepoID)
	if err != nil {
		return ReviewResult{}, err
	}
	_, remote, slug := s.resolveGitHubConfig(ctx, repo.RootPath)
	client, ok := remote.(delivery.ReviewClient)
	if !ok || !strings.EqualFold(slug, checkpoint.PRRepo) {
		return ReviewResult{}, core.AuthDenied("review_repo_changed", "approved review repository or transport is unavailable")
	}
	inst, _, err := s.loadInstallation()
	if err != nil {
		return ReviewResult{}, err
	}
	status, err := client.GetPRStatus(ctx, checkpoint.PRRepo, number)
	if err != nil {
		return ReviewResult{}, err
	}
	save := func(next core.TaskState, stale string) (ReviewResult, error) {
		raw, err := json.Marshal(checkpoint)
		if err != nil {
			return ReviewResult{}, err
		}
		if task.State != next || task.CheckpointJSON != string(raw) {
			if err := s.store.ApplyReviewCheckpoint(ctx, id, task.Version, next, string(raw), stale); err != nil {
				return ReviewResult{}, err
			}
			task, err = s.store.GetTask(ctx, id)
			if err != nil {
				return ReviewResult{}, err
			}
		}
		return ReviewResult{Task: task, PendingSignal: checkpoint.ReviewSignal, PendingReason: checkpoint.ReviewReason}, nil
	}
	clear := func() {
		checkpoint.ReviewSignal, checkpoint.ReviewReason, checkpoint.ReviewSummary = "", "", ""
	}
	if status.Number != number || status.HeadBranch != checkpoint.PRBranch || status.BaseBranch != checkpoint.PRBaseBranch ||
		!strings.EqualFold(status.HeadRepo, checkpoint.PRRepo) || !strings.EqualFold(status.BaseRepo, checkpoint.PRRepo) {
		clear()
		checkpoint.Step, checkpoint.Reason = "waiting", "review_target_changed"
		return save(core.TaskWaiting, checkpoint.Reason)
	}
	if status.State == "closed" {
		clear()
		checkpoint.Step = "closed"
		checkpoint.Reason = "closed_unmerged"
		if status.Merged {
			checkpoint.Step, checkpoint.Reason = "merged", "merged"
		}
		return save(core.TaskTerminal, "")
	}
	if status.State != "open" || status.HeadSHA != checkpoint.PRHead || status.BaseSHA != task.BaseRev {
		clear()
		checkpoint.Step, checkpoint.Reason = "waiting", "review_head_or_base_changed"
		return save(core.TaskWaiting, checkpoint.Reason)
	}
	if task.State == core.TaskPaused {
		return ReviewResult{Task: task}, nil
	}
	if checkpoint.Reason == "review_head_or_base_changed" || checkpoint.Reason == "review_target_changed" {
		return ReviewResult{Task: task}, nil
	}
	grant, err := s.store.GetGrant(ctx, task.GrantID)
	if err != nil {
		return ReviewResult{}, err
	}
	if !grant.ExpiresAt.After(s.clock.Now()) || grant.Validity != core.GrantActive ||
		!containsStr(grant.Permissions, "implement") || !containsStr(grant.Permissions, "publish") {
		clear()
		checkpoint.Step, checkpoint.Reason = "waiting", "review_grant_inactive"
		return save(core.TaskWaiting, "")
	}
	signals, err := client.ReviewSignals(ctx, checkpoint.PRRepo, number, checkpoint.PRHead, inst.TrustedActors, inst.ReviewChecks)
	if err != nil {
		return ReviewResult{}, err
	}
	for _, signal := range signals {
		if signal.ID == "" || slices.Contains(checkpoint.CompletedReviewSignals, signal.ID) {
			continue
		}
		switch signal.Reason {
		case "review-rejection":
			if !containsStr(inst.TrustedActors, signal.Actor) {
				continue
			}
		case "ci-failure":
			if !slices.Contains(inst.ReviewChecks, delivery.TrustedCheck{Name: signal.CheckName, AppID: signal.CheckAppID}) {
				continue
			}
		default:
			continue
		}
		paths := signal.Paths
		if len(paths) == 0 {
			paths = grant.AllowedPaths
		}
		used := checkpoint.ReviewRevisions
		if checkpoint.StartedReview == signal.ID {
			used--
		}
		decision, err := delivery.EvaluatePRLifecycle(ctx, nil, task, grant, delivery.PRLifecycleInput{
			PRStatus: status, TrustedActors: inst.TrustedActors, FeedbackActor: signal.Actor,
			RequestedPaths: paths, CIFailed: signal.Reason == "ci-failure", RevisionsUsed: used,
		})
		if err != nil {
			return ReviewResult{}, err
		}
		if decision.Action != delivery.RevisionProceed {
			clear()
			checkpoint.Step, checkpoint.Reason = "waiting", "review_needs_authorization"
			return save(core.TaskWaiting, "")
		}
		checkpoint.Step, checkpoint.Reason = "in-review", ""
		checkpoint.ReviewSignal, checkpoint.ReviewReason = signal.ID, signal.Reason
		checkpoint.ReviewSummary = truncateStr(core.Redact(signal.Summary), 1024)
		return save(core.TaskInReview, "")
	}
	if checkpoint.ReviewSignal != "" {
		clear()
		return save(task.State, "")
	}
	return ReviewResult{Task: task}, nil
}

// RefreshOpenReviews records connected review state. Revisions are dispatched by
// a trusted operator through resume and use the existing grant and verifier.
func (s *Service) RefreshOpenReviews(ctx context.Context) error {
	inst, present, err := s.loadInstallation()
	if err != nil || !present || !inst.PollReviews {
		return err
	}
	tasks, err := s.store.ListTasks(ctx, "", 50)
	if err != nil {
		return err
	}
	var firstErr error
	for _, task := range tasks {
		if task.State != core.TaskInReview || task.RemoteMarker == "" {
			continue
		}
		if _, err := s.RefreshReview(ctx, task.TaskID); err != nil && firstErr == nil {
			firstErr = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return firstErr
}
