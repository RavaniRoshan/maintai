package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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
		_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "uncertain", "{}")
		return PublishPRResult{}, core.Uncertain("pr_create_uncertain", fmt.Sprintf("PR creation outcome uncertain: %v", err))
	}

	res := PublishPRResult{OutboxID: ob.OutboxID, PRNumber: prNum, Draft: isDraft, Reused: false}
	b, _ := json.Marshal(res)
	_ = st.MarkOutboxComplete(ctx, ob.OutboxID, "completed", string(b))
	return res, nil
}
