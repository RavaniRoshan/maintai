package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

const MaxLocalIssueBytes = 64 * 1024

// LocalTaskInput captures a manual CLI solve request via file or inline text (§13, §17).
type LocalTaskInput struct {
	RepoID    string
	BaseRev   string
	Actor     string
	Policy    policy.EffectivePolicy
	FilePath  string
	LocalText string
}

// IngestLocalTask validates local task input, creates a scoped durable grant, and deduplicates
// nonterminal canonical tasks in SQLite (R04, R06, B07).
func IngestLocalTask(ctx context.Context, st *state.Store, clk core.Clock, in LocalTaskInput) (state.TaskRecord, bool, error) {
	if st == nil {
		return state.TaskRecord{}, false, core.InvalidInput("nil_store", "state store is required")
	}
	if clk == nil {
		clk = core.RealClock{}
	}
	if in.RepoID == "" || in.BaseRev == "" {
		return state.TaskRecord{}, false, core.InvalidInput("missing_repo_context", "repoId and baseRev are required")
	}
	if in.Actor == "" {
		return state.TaskRecord{}, false, core.AuthDenied("missing_actor", "verified local actor is required")
	}

	var sourceKind string
	var snapshot string
	switch {
	case in.FilePath != "":
		info, err := os.Lstat(in.FilePath)
		if err != nil {
			return state.TaskRecord{}, false, core.InvalidInput("issue_file_unreadable", fmt.Sprintf("cannot stat %s: %v", in.FilePath, err))
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return state.TaskRecord{}, false, core.InvalidInput("issue_file_unsafe", "issue file must be a regular non-symlink file")
		}
		if info.Size() == 0 || info.Size() > MaxLocalIssueBytes {
			return state.TaskRecord{}, false, core.InvalidInput("issue_file_size", fmt.Sprintf("issue file size must be between 1 and %d bytes", MaxLocalIssueBytes))
		}
		b, err := os.ReadFile(in.FilePath)
		if err != nil {
			return state.TaskRecord{}, false, core.InvalidInput("issue_file_read", err.Error())
		}
		snapshot = strings.TrimSpace(string(b))
		sourceKind = "file"
	case strings.TrimSpace(in.LocalText) != "":
		if len(in.LocalText) > MaxLocalIssueBytes {
			return state.TaskRecord{}, false, core.InvalidInput("issue_text_size", fmt.Sprintf("local task text exceeds %d bytes", MaxLocalIssueBytes))
		}
		snapshot = strings.TrimSpace(in.LocalText)
		sourceKind = "text"
	default:
		return state.TaskRecord{}, false, core.InvalidInput("missing_task_input", "provide --file PATH or local task text")
	}

	if snapshot == "" {
		return state.TaskRecord{}, false, core.InvalidInput("empty_task_snapshot", "task description cannot be empty")
	}

	sum := sha256.Sum256([]byte(sourceKind + ":" + snapshot))
	canonicalKey := "local:" + hex.EncodeToString(sum[:8])
	taskID := "t_" + hex.EncodeToString(sum[:6]) + "_" + uuid.NewString()[:4]
	grantID := "g_" + uuid.NewString()[:10]

	objective := snapshot
	if len(objective) > 4000 {
		objective = objective[:4000]
	}

	grant := state.GrantRecord{
		GrantID:       grantID,
		RepoID:        in.RepoID,
		CanonicalKey:  canonicalKey,
		Actor:         in.Actor,
		SourceKind:    sourceKind,
		IssueSnapshot: snapshot,
		AllowedPaths:  in.Policy.WritePaths,
		Permissions:   []string{"investigate", "implement", "verify", "export"},
		MaxSeconds:    in.Policy.Limits.TaskSeconds,
		MaxAttempts:   in.Policy.Limits.MaxAttempts,
		MaxRevisions:  in.Policy.Limits.MaxRevisions,
		ExpiresAt:     clk.Now().UTC().Add(7 * 24 * time.Hour),
		Validity:      core.GrantActive,
		PolicyRev:     "1",
	}

	task := state.TaskRecord{
		TaskID:            taskID,
		CanonicalKey:      canonicalKey,
		RepoID:            in.RepoID,
		AgentName:         in.Policy.Agent.Name,
		SourceKind:        sourceKind,
		ObjectiveSnapshot: objective,
		State:             core.TaskAuthorized,
		GrantID:           grantID,
		BaseRev:           in.BaseRev,
		Version:           1,
		CheckpointJSON:    `{"step":"authorized"}`,
	}

	return st.CreateOrGetTaskWithGrant(ctx, task, grant)
}
