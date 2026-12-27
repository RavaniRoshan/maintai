package delivery

import (
	"context"
	"fmt"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
)

// PRStatus mirrors remote pull request lifecycle state (§22).
type PRStatus struct {
	Number     int
	State      string // "open", "closed"
	Merged     bool
	Draft      bool
	HeadSHA    string
	BaseSHA    string
	HeadBranch string
	BaseBranch string
	HeadRepo   string
	BaseRepo   string
}

// RevisionAction enumerates runtime decisions for an in-review PR (§18, R12).
type RevisionAction string

const (
	RevisionProceed       RevisionAction = "proceed"
	RevisionAwaitApproval RevisionAction = "await_approval"
	RevisionCloseMerged   RevisionAction = "close_merged"
	RevisionCloseUnmerged RevisionAction = "close_unmerged"
	RevisionWait          RevisionAction = "wait"
)

// PRLifecycleInput supplies remote PR status, reviewer feedback, and grant limits.
type PRLifecycleInput struct {
	PRStatus       PRStatus
	TrustedActors  []string
	RevisionsUsed  int
	FeedbackActor  string
	RequestedPaths []string
	CIFailed       bool
}

// RevisionDecision captures the authorized next task state and reason.
type RevisionDecision struct {
	Action        RevisionAction
	NextTaskState core.TaskState
	Reason        string
}

// EvaluatePRLifecycle enforces R12 & T12: reuses the grant for in-scope revisions,
// sends scope expansions to human waiting state, and separates merged vs unmerged closures.
func EvaluatePRLifecycle(ctx context.Context, st *state.Store, task state.TaskRecord, grant state.GrantRecord, in PRLifecycleInput) (RevisionDecision, error) {
	if in.PRStatus.State == "closed" {
		if st != nil {
			_ = st.ReleasePathLocks(ctx, task.TaskID)
		}
		if in.PRStatus.Merged {
			if st != nil && task.State != core.TaskTerminal {
				_ = st.UpdateTaskState(ctx, task.TaskID, task.Version, core.TaskTerminal, `{"step":"merged","outcome":"merged"}`)
			}
			return RevisionDecision{
				Action:        RevisionCloseMerged,
				NextTaskState: core.TaskTerminal,
				Reason:        fmt.Sprintf("PR #%d merged", in.PRStatus.Number),
			}, nil
		}
		if st != nil && task.State != core.TaskTerminal {
			_ = st.UpdateTaskState(ctx, task.TaskID, task.Version, core.TaskTerminal, `{"step":"closed","outcome":"closed_unmerged"}`)
		}
		return RevisionDecision{
			Action:        RevisionCloseUnmerged,
			NextTaskState: core.TaskTerminal,
			Reason:        fmt.Sprintf("PR #%d closed without merging", in.PRStatus.Number),
		}, nil
	}

	if grant.Validity != core.GrantActive {
		return RevisionDecision{Action: RevisionAwaitApproval, NextTaskState: core.TaskPaused, Reason: "grant is not active"}, nil
	}
	if in.RevisionsUsed >= grant.MaxRevisions {
		return RevisionDecision{Action: RevisionAwaitApproval, NextTaskState: core.TaskBlocked, Reason: "maxRevisions exhausted"}, nil
	}

	for _, reqPath := range in.RequestedPaths {
		if !policy.IsPathAllowed(reqPath, grant.AllowedPaths, policy.DefaultProtectedPaths) {
			if st != nil {
				_ = st.UpdateTaskState(ctx, task.TaskID, task.Version, core.TaskWaiting, fmt.Sprintf(`{"step":"waiting","reason":"scope_expansion","requestedPath":%q}`, reqPath))
			}
			return RevisionDecision{
				Action:        RevisionAwaitApproval,
				NextTaskState: core.TaskWaiting,
				Reason:        fmt.Sprintf("requested path %q expands beyond authorized grant paths", reqPath),
			}, nil
		}
	}

	if in.FeedbackActor != "" && !containsActor(in.TrustedActors, in.FeedbackActor) && !in.CIFailed {
		return RevisionDecision{Action: RevisionWait, NextTaskState: task.State, Reason: "awaiting trusted reviewer feedback"}, nil
	}

	if len(in.RequestedPaths) > 0 || in.CIFailed {
		return RevisionDecision{
			Action:        RevisionProceed,
			NextTaskState: core.TaskAuthorized,
			Reason:        "authorized in-scope revision cycle",
		}, nil
	}
	return RevisionDecision{Action: RevisionWait, NextTaskState: task.State, Reason: "no pending feedback"}, nil
}

func containsActor(trusted []string, actor string) bool {
	for _, a := range trusted {
		if a == actor {
			return true
		}
	}
	return false
}
