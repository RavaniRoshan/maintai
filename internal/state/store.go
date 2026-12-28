package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

type RepositoryRecord struct {
	RepoID            string `json:"repoId"`
	RootPath          string `json:"rootPath"`
	AppliedGeneration int    `json:"appliedGeneration"`
	PolicyDigest      string `json:"policyDigest"`
	ActivePlanID      string `json:"activePlanId"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

type AgentRecord struct {
	RepoID     string `json:"repoId"`
	Name       string `json:"name"`
	ConfigJSON string `json:"configJson"`
	Generation int    `json:"generation"`
	UpdatedAt  string `json:"updatedAt"`
}

type PlanRecord struct {
	PlanID       string `json:"planId"`
	RepoID       string `json:"repoId"`
	BaseRev      string `json:"baseRev"`
	ConfigDigest string `json:"configDigest"`
	Generation   int    `json:"generation"`
	PlanJSON     string `json:"planJson"`
	AppliedAt    string `json:"appliedAt"`
	CreatedAt    string `json:"createdAt"`
}

type GrantRecord struct {
	GrantID       string             `json:"grantId"`
	RepoID        string             `json:"repoId"`
	CanonicalKey  string             `json:"canonicalKey"`
	Actor         string             `json:"actor"`
	SourceKind    string             `json:"sourceKind"`
	IssueSnapshot string             `json:"issueSnapshot"`
	AllowedPaths  []string           `json:"allowedPaths"`
	Permissions   []string           `json:"permissions"`
	MaxSeconds    int                `json:"maxSeconds"`
	MaxAttempts   int                `json:"maxAttempts"`
	MaxRevisions  int                `json:"maxRevisions"`
	ExpiresAt     time.Time          `json:"expiresAt"`
	Validity      core.GrantValidity `json:"validity"`
	PolicyRev     string             `json:"policyRev"`
	CreatedAt     string             `json:"createdAt"`
	UpdatedAt     string             `json:"updatedAt"`
}

type TaskRecord struct {
	TaskID            string         `json:"taskId"`
	CanonicalKey      string         `json:"canonicalKey"`
	RepoID            string         `json:"repoId"`
	AgentName         string         `json:"agentName"`
	SourceKind        string         `json:"sourceKind"`
	ObjectiveSnapshot string         `json:"objectiveSnapshot"`
	State             core.TaskState `json:"state"`
	GrantID           string         `json:"grantId"`
	BaseRev           string         `json:"baseRev"`
	RemoteMarker      string         `json:"remoteMarker"`
	Version           int            `json:"version"`
	CheckpointJSON    string         `json:"checkpointJson"`
	CreatedAt         string         `json:"createdAt"`
	UpdatedAt         string         `json:"updatedAt"`
}

type LeaseRecord struct {
	LeaseKey     string `json:"leaseKey"`
	TaskID       string `json:"taskId"`
	RunID        string `json:"runId"`
	FencingToken int64  `json:"fencingToken"`
	ExpiresAt    string `json:"expiresAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type ExecutionRecord struct {
	RunID         string                `json:"runId"`
	TaskID        string                `json:"taskId"`
	Step          string                `json:"step"`
	Engine        string                `json:"engine"`
	FencingToken  int64                 `json:"fencingToken"`
	HeartbeatAt   string                `json:"heartbeatAt"`
	Attempt       int                   `json:"attempt"`
	State         core.ExecutionState   `json:"state"`
	Outcome       core.ExecutionOutcome `json:"outcome"`
	WorkspacePath string                `json:"workspacePath"`
	Summary       string                `json:"summary"`
	StartedAt     string                `json:"startedAt"`
	FinishedAt    string                `json:"finishedAt"`
}

type EvidenceRecord struct {
	EvidenceID         string           `json:"evidenceId"`
	TaskID             string           `json:"taskId"`
	RunID              string           `json:"runId"`
	BaseRev            string           `json:"baseRev"`
	CandidateTree      string           `json:"candidateTree"`
	EnvironmentRef     string           `json:"environmentRef"`
	WitnessRef         string           `json:"witnessRef"`
	Grade              core.Grade       `json:"grade"`
	Disposition        core.Disposition `json:"disposition"`
	Valid              bool             `json:"valid"`
	InvalidationReason string           `json:"invalidationReason"`
	EvidenceJSON       string           `json:"evidenceJson"`
	CreatedAt          string           `json:"createdAt"`
}

type OutboxRecord struct {
	OutboxID      string `json:"outboxId"`
	SideEffectKey string `json:"sideEffectKey"`
	TaskID        string `json:"taskId"`
	Operation     string `json:"operation"`
	CandidateTree string `json:"candidateTree"`
	Target        string `json:"target"`
	Status        string `json:"status"`
	ResultJSON    string `json:"resultJson"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type AuditRecord struct {
	AuditID   string `json:"auditId"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	BeforeRef string `json:"beforeRef"`
	AfterRef  string `json:"afterRef"`
	Result    string `json:"result"`
	Message   string `json:"message"`
	CreatedAt string `json:"createdAt"`
}

type LedgerRecord struct {
	LedgerID        string `json:"ledgerId"`
	TaskID          string `json:"taskId"`
	RunID           string `json:"runId"`
	Kind            string `json:"kind"`
	ReservedSeconds int    `json:"reservedSeconds"`
	UsedSeconds     int    `json:"usedSeconds"`
	InputTokens     int    `json:"inputTokens"`
	OutputTokens    int    `json:"outputTokens"`
	CostMicrosUSD   *int64 `json:"costMicrosUsd"`
	Settled         bool   `json:"settled"`
	CreatedAt       string `json:"createdAt"`
}

// UpsertRepository registers or updates repository root metadata without resetting applied_generation.
func (s *Store) UpsertRepository(ctx context.Context, r RepositoryRecord) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO repositories (repo_id, root_path, applied_generation, policy_digest, active_plan_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo_id) DO UPDATE SET
			root_path = excluded.root_path,
			policy_digest = CASE WHEN excluded.policy_digest != '' THEN excluded.policy_digest ELSE repositories.policy_digest END,
			updated_at = excluded.updated_at
	`, r.RepoID, r.RootPath, r.AppliedGeneration, r.PolicyDigest, r.ActivePlanID, now, now)
	return err
}

// GetRepository returns a repository record by ID.
func (s *Store) GetRepository(ctx context.Context, repoID string) (RepositoryRecord, error) {
	var r RepositoryRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT repo_id, root_path, applied_generation, policy_digest, active_plan_id, created_at, updated_at
		FROM repositories WHERE repo_id = ?
	`, repoID).Scan(&r.RepoID, &r.RootPath, &r.AppliedGeneration, &r.PolicyDigest, &r.ActivePlanID, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, core.MissingCapability("repo_not_registered", fmt.Sprintf("repository %q is not registered", repoID))
	}
	return r, err
}

// SavePlan persists a proposed plan record.
func (s *Store) SavePlan(ctx context.Context, p PlanRecord) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO plans (plan_id, repo_id, base_rev, config_digest, generation, plan_json, applied_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(plan_id) DO NOTHING
	`, p.PlanID, p.RepoID, p.BaseRev, p.ConfigDigest, p.Generation, p.PlanJSON, p.AppliedAt, now)
	return err
}

// GetPlan retrieves a plan by ID.
func (s *Store) GetPlan(ctx context.Context, planID string) (PlanRecord, error) {
	var p PlanRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT plan_id, repo_id, base_rev, config_digest, generation, plan_json, applied_at, created_at
		FROM plans WHERE plan_id = ?
	`, planID).Scan(&p.PlanID, &p.RepoID, &p.BaseRev, &p.ConfigDigest, &p.Generation, &p.PlanJSON, &p.AppliedAt, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return p, core.InvalidInput("plan_not_found", fmt.Sprintf("plan %q does not exist", planID))
	}
	return p, err
}

// ApplyPlan atomically validates expectedGeneration and registers agents for the plan.
// Re-applying the already-active plan returns the existing generation idempotently.
func (s *Store) ApplyPlan(ctx context.Context, planID string, expectedGeneration int, agents []AgentRecord) (int, error) {
	now := s.nowStr()
	var finalGen int
	err := s.withinTx(ctx, func(tx *sql.Tx) error {
		var p PlanRecord
		if err := tx.QueryRowContext(ctx, `
			SELECT plan_id, repo_id, base_rev, config_digest, generation, plan_json, applied_at, created_at
			FROM plans WHERE plan_id = ?
		`, planID).Scan(&p.PlanID, &p.RepoID, &p.BaseRev, &p.ConfigDigest, &p.Generation, &p.PlanJSON, &p.AppliedAt, &p.CreatedAt); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return core.InvalidInput("plan_not_found", fmt.Sprintf("plan %q not found", planID))
			}
			return err
		}

		var activeGen int
		var activePlanID string
		var activeDigest string
		if err := tx.QueryRowContext(ctx, `
			SELECT applied_generation, active_plan_id, policy_digest FROM repositories WHERE repo_id = ?
		`, p.RepoID).Scan(&activeGen, &activePlanID, &activeDigest); err != nil {
			return err
		}

		if activePlanID == p.PlanID || (activeGen > 0 && activeDigest == p.ConfigDigest && p.AppliedAt != "") {
			finalGen = activeGen
			return nil
		}
		if expectedGeneration >= 0 && activeGen != expectedGeneration {
			return core.Blocked("stale_plan_generation", fmt.Sprintf("expected generation %d, current generation is %d", expectedGeneration, activeGen))
		}

		newGen := activeGen + 1
		if _, err := tx.ExecContext(ctx, `
			UPDATE repositories
			SET applied_generation = ?, policy_digest = ?, active_plan_id = ?, updated_at = ?
			WHERE repo_id = ?
		`, newGen, p.ConfigDigest, p.PlanID, now, p.RepoID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE plans SET applied_at = ?, generation = ? WHERE plan_id = ?
		`, now, newGen, p.PlanID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE repo_id = ?`, p.RepoID); err != nil {
			return err
		}
		for _, a := range agents {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO agents (repo_id, name, config_json, generation, updated_at)
				VALUES (?, ?, ?, ?, ?)
			`, p.RepoID, a.Name, a.ConfigJSON, newGen, now); err != nil {
				return err
			}
		}
		finalGen = newGen
		return nil
	})
	return finalGen, err
}

// CreateOrGetTaskWithGrant inserts a new grant and task, or returns the active nonterminal canonical task.
func (s *Store) CreateOrGetTaskWithGrant(ctx context.Context, task TaskRecord, grant GrantRecord) (TaskRecord, bool, error) {
	now := s.nowStr()
	var result TaskRecord
	var created bool
	allowedJSON, err := json.Marshal(grant.AllowedPaths)
	if err != nil {
		return result, false, err
	}
	permsJSON, err := json.Marshal(grant.Permissions)
	if err != nil {
		return result, false, err
	}

	err = s.withinTx(ctx, func(tx *sql.Tx) error {
		var existingID string
		err := tx.QueryRowContext(ctx, `
			SELECT task_id FROM tasks
			WHERE repo_id = ? AND canonical_key = ? AND state != 'terminal'
		`, task.RepoID, task.CanonicalKey).Scan(&existingID)
		if err == nil {
			t, err := getTaskTx(ctx, tx, existingID)
			if err != nil {
				return err
			}
			result = t
			created = false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO grants (grant_id, repo_id, canonical_key, actor, source_kind, issue_snapshot, allowed_paths_json, permissions_json, max_seconds, max_attempts, max_revisions, expires_at, validity, policy_rev, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, grant.GrantID, grant.RepoID, grant.CanonicalKey, grant.Actor, grant.SourceKind, core.Redact(grant.IssueSnapshot), string(allowedJSON), string(permsJSON), grant.MaxSeconds, grant.MaxAttempts, grant.MaxRevisions, grant.ExpiresAt.UTC().Format(time.RFC3339Nano), string(grant.Validity), grant.PolicyRev, now, now); err != nil {
			return err
		}

		chk := task.CheckpointJSON
		if chk == "" {
			chk = "{}"
		}
		ver := task.Version
		if ver <= 0 {
			ver = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO tasks (task_id, canonical_key, repo_id, agent_name, source_kind, objective_snapshot, state, grant_id, base_rev, remote_marker, version, checkpoint_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, task.TaskID, task.CanonicalKey, task.RepoID, task.AgentName, task.SourceKind, core.Redact(task.ObjectiveSnapshot), string(task.State), grant.GrantID, task.BaseRev, task.RemoteMarker, ver, chk, now, now); err != nil {
			return err
		}
		t, err := getTaskTx(ctx, tx, task.TaskID)
		if err != nil {
			return err
		}
		result = t
		created = true
		return nil
	})
	return result, created, err
}

// UpgradeTaskGrant atomically binds a higher-authority grant onto an existing task and revokes the prior grant.
func (s *Store) UpgradeTaskGrant(ctx context.Context, taskID string, expectedVersion int, newGrant GrantRecord, nextState core.TaskState, checkpointJSON string) (TaskRecord, error) {
	now := s.nowStr()
	allowedJSON, err := json.Marshal(newGrant.AllowedPaths)
	if err != nil {
		return TaskRecord{}, err
	}
	permsJSON, err := json.Marshal(newGrant.Permissions)
	if err != nil {
		return TaskRecord{}, err
	}
	if checkpointJSON == "" {
		checkpointJSON = "{}"
	}
	var updated TaskRecord
	err = s.withinTx(ctx, func(tx *sql.Tx) error {
		cur, err := getTaskTx(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if cur.Version != expectedVersion {
			return core.InvalidInput("version_conflict", fmt.Sprintf("task %s version mismatch", taskID))
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO grants (grant_id, repo_id, canonical_key, actor, source_kind, issue_snapshot, allowed_paths_json, permissions_json, max_seconds, max_attempts, max_revisions, expires_at, validity, policy_rev, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, newGrant.GrantID, newGrant.RepoID, newGrant.CanonicalKey, newGrant.Actor, newGrant.SourceKind, core.Redact(newGrant.IssueSnapshot), string(allowedJSON), string(permsJSON), newGrant.MaxSeconds, newGrant.MaxAttempts, newGrant.MaxRevisions, newGrant.ExpiresAt.UTC().Format(time.RFC3339Nano), string(newGrant.Validity), newGrant.PolicyRev, now, now); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET state = ?, grant_id = ?, objective_snapshot = ?, version = version + 1, checkpoint_json = ?, updated_at = ?
			WHERE task_id = ? AND version = ?
		`, string(nextState), newGrant.GrantID, core.Redact(newGrant.IssueSnapshot), checkpointJSON, now, taskID, expectedVersion)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return core.InvalidInput("version_conflict", fmt.Sprintf("task %s concurrent update", taskID))
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE grants SET validity = ?, updated_at = ? WHERE grant_id = ?
		`, string(core.GrantRevoked), now, cur.GrantID); err != nil {
			return err
		}
		updated, err = getTaskTx(ctx, tx, taskID)
		return err
	})
	return updated, err
}

// GetTask retrieves a task by ID.
func (s *Store) GetTask(ctx context.Context, taskID string) (TaskRecord, error) {
	var t TaskRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT task_id, canonical_key, repo_id, agent_name, source_kind, objective_snapshot, state, grant_id, base_rev, remote_marker, version, checkpoint_json, created_at, updated_at
		FROM tasks WHERE task_id = ?
	`, taskID).Scan(&t.TaskID, &t.CanonicalKey, &t.RepoID, &t.AgentName, &t.SourceKind, &t.ObjectiveSnapshot, &t.State, &t.GrantID, &t.BaseRev, &t.RemoteMarker, &t.Version, &t.CheckpointJSON, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, core.InvalidInput("task_not_found", fmt.Sprintf("task %q not found", taskID))
	}
	return t, err
}

func getTaskTx(ctx context.Context, tx *sql.Tx, taskID string) (TaskRecord, error) {
	var t TaskRecord
	err := tx.QueryRowContext(ctx, `
		SELECT task_id, canonical_key, repo_id, agent_name, source_kind, objective_snapshot, state, grant_id, base_rev, remote_marker, version, checkpoint_json, created_at, updated_at
		FROM tasks WHERE task_id = ?
	`, taskID).Scan(&t.TaskID, &t.CanonicalKey, &t.RepoID, &t.AgentName, &t.SourceKind, &t.ObjectiveSnapshot, &t.State, &t.GrantID, &t.BaseRev, &t.RemoteMarker, &t.Version, &t.CheckpointJSON, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

// ListTasks returns tasks for a repository (or all tasks if repoID is empty), most recent first.
func (s *Store) ListTasks(ctx context.Context, repoID string, limit int) ([]TaskRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if repoID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT task_id, canonical_key, repo_id, agent_name, source_kind, objective_snapshot, state, grant_id, base_rev, remote_marker, version, checkpoint_json, created_at, updated_at
			FROM tasks ORDER BY created_at DESC LIMIT ?
		`, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT task_id, canonical_key, repo_id, agent_name, source_kind, objective_snapshot, state, grant_id, base_rev, remote_marker, version, checkpoint_json, created_at, updated_at
			FROM tasks WHERE repo_id = ? ORDER BY created_at DESC LIMIT ?
		`, repoID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TaskRecord
	for rows.Next() {
		var t TaskRecord
		if err := rows.Scan(&t.TaskID, &t.CanonicalKey, &t.RepoID, &t.AgentName, &t.SourceKind, &t.ObjectiveSnapshot, &t.State, &t.GrantID, &t.BaseRev, &t.RemoteMarker, &t.Version, &t.CheckpointJSON, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UpdateTaskState advances task state and checkpoint using optimistic version checking.
func (s *Store) UpdateTaskState(ctx context.Context, taskID string, expectedVersion int, nextState core.TaskState, checkpointJSON string) error {
	now := s.nowStr()
	if checkpointJSON == "" {
		checkpointJSON = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE tasks
		SET state = ?, checkpoint_json = ?, version = version + 1, updated_at = ?
		WHERE task_id = ? AND version = ?
	`, string(nextState), checkpointJSON, now, taskID, expectedVersion)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return core.Blocked("task_version_conflict", fmt.Sprintf("task %q version %d conflict or not found", taskID, expectedVersion))
	}
	return nil
}

// AcquireLease issues a monotonically increasing fencing token for a task execution.
func (s *Store) AcquireLease(ctx context.Context, taskID, runID, step, engine, workspacePath string, ttl time.Duration) (LeaseRecord, error) {
	nowTime := s.clock.Now().UTC()
	now := nowTime.Format(time.RFC3339Nano)
	exp := nowTime.Add(ttl).Format(time.RFC3339Nano)
	var lease LeaseRecord

	err := s.withinTx(ctx, func(tx *sql.Tx) error {
		var maxToken int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(fencing_token), 0) FROM executions WHERE task_id = ?`, taskID).Scan(&maxToken); err != nil {
			return err
		}

		var existingToken int64
		var existingExp string
		err := tx.QueryRowContext(ctx, `SELECT fencing_token, expires_at FROM leases WHERE task_id = ?`, taskID).Scan(&existingToken, &existingExp)
		if err == nil {
			expT, parseErr := time.Parse(time.RFC3339Nano, existingExp)
			if parseErr == nil && expT.After(nowTime) {
				return core.Blocked("lease_held", fmt.Sprintf("task %q already holds active lease token %d until %s", taskID, existingToken, existingExp))
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM leases WHERE task_id = ?`, taskID); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		var attempt int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(attempt), 0) + 1 FROM executions WHERE task_id = ?`, taskID).Scan(&attempt); err != nil {
			return err
		}

		newToken := maxToken + 1
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO executions (run_id, task_id, step, engine, fencing_token, heartbeat_at, attempt, state, workspace_path, started_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, runID, taskID, step, engine, newToken, now, attempt, string(core.ExecutionRunning), workspacePath, now); err != nil {
			return err
		}

		leaseKey := "lease:" + taskID
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO leases (lease_key, task_id, run_id, fencing_token, expires_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, leaseKey, taskID, runID, newToken, exp, now); err != nil {
			return err
		}

		lease = LeaseRecord{
			LeaseKey:     leaseKey,
			TaskID:       taskID,
			RunID:        runID,
			FencingToken: newToken,
			ExpiresAt:    exp,
			UpdatedAt:    now,
		}
		return nil
	})
	return lease, err
}

// FinishExecution finalizes an execution and advances the task only if fencingToken still owns the active lease.
func (s *Store) FinishExecution(ctx context.Context, runID string, fencingToken int64, outcome core.ExecutionOutcome, summary string, nextTaskState core.TaskState, checkpointJSON string) error {
	return s.finishExecution(ctx, runID, fencingToken, outcome, summary, nextTaskState, checkpointJSON, "")
}

func (s *Store) FinishPublishedExecution(ctx context.Context, runID string, fencingToken int64, summary, checkpointJSON, marker string) error {
	return s.finishExecution(ctx, runID, fencingToken, core.OutcomeSuccess, summary, core.TaskInReview, checkpointJSON, marker)
}

func (s *Store) finishExecution(ctx context.Context, runID string, fencingToken int64, outcome core.ExecutionOutcome, summary string, nextTaskState core.TaskState, checkpointJSON, marker string) error {
	now := s.nowStr()
	if checkpointJSON == "" {
		checkpointJSON = "{}"
	}
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		var taskID string
		var activeToken int64
		err := tx.QueryRowContext(ctx, `
			SELECT task_id, fencing_token FROM leases WHERE run_id = ?
		`, runID).Scan(&taskID, &activeToken)
		if errors.Is(err, sql.ErrNoRows) {
			return core.Blocked("stale_lease", fmt.Sprintf("execution %q does not own an active lease", runID))
		}
		if err != nil {
			return err
		}
		if activeToken != fencingToken {
			return core.Blocked("stale_fencing_token", fmt.Sprintf("execution %q token %d != active %d", runID, fencingToken, activeToken))
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE executions
			SET state = ?, outcome = ?, summary = ?, finished_at = ?
			WHERE run_id = ? AND fencing_token = ?
		`, string(core.ExecutionFinished), string(outcome), core.Redact(summary), now, runID, fencingToken); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET state = ?, checkpoint_json = ?, remote_marker=CASE WHEN ?='' THEN remote_marker ELSE ? END,
			    version = version + 1, updated_at = ?
			WHERE task_id = ?
		`, string(nextTaskState), checkpointJSON, marker, marker, now, taskID); err != nil {
			return err
		}

		_, err = tx.ExecContext(ctx, `DELETE FROM leases WHERE run_id = ? AND fencing_token = ?`, runID, fencingToken)
		return err
	})
}

// SaveEvidence stores verification evidence linked to a task and run.
func (s *Store) SaveEvidence(ctx context.Context, e EvidenceRecord) error {
	now := s.nowStr()
	validInt := 0
	if e.Valid {
		validInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO evidence (evidence_id, task_id, run_id, base_rev, candidate_tree, environment_ref, witness_ref, grade, disposition, valid, invalidation_reason, evidence_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, e.EvidenceID, e.TaskID, e.RunID, e.BaseRev, e.CandidateTree, e.EnvironmentRef, e.WitnessRef, string(e.Grade), string(e.Disposition), validInt, e.InvalidationReason, e.EvidenceJSON, now)
	return err
}

// LatestEvidence returns the newest valid evidence record for taskID.
func (s *Store) LatestEvidence(ctx context.Context, taskID string) (EvidenceRecord, error) {
	var e EvidenceRecord
	var validInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT evidence_id, task_id, run_id, base_rev, candidate_tree, environment_ref, witness_ref, grade, disposition, valid, invalidation_reason, evidence_json, created_at
		FROM evidence WHERE task_id = ? ORDER BY created_at DESC LIMIT 1
	`, taskID).Scan(&e.EvidenceID, &e.TaskID, &e.RunID, &e.BaseRev, &e.CandidateTree, &e.EnvironmentRef, &e.WitnessRef, &e.Grade, &e.Disposition, &validInt, &e.InvalidationReason, &e.EvidenceJSON, &e.CreatedAt)
	e.Valid = validInt == 1
	if errors.Is(err, sql.ErrNoRows) {
		return e, core.MissingCapability("evidence_not_found", fmt.Sprintf("no evidence recorded for task %q", taskID))
	}
	return e, err
}

// RecordLedger writes a resource/usage ledger row.
func (s *Store) RecordLedger(ctx context.Context, l LedgerRecord) error {
	now := s.nowStr()
	settled := 0
	if l.Settled {
		settled = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO ledger (ledger_id, task_id, run_id, kind, reserved_seconds, used_seconds, input_tokens, output_tokens, cost_micros_usd, settled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, l.LedgerID, l.TaskID, l.RunID, l.Kind, l.ReservedSeconds, l.UsedSeconds, l.InputTokens, l.OutputTokens, l.CostMicrosUSD, settled, now)
	return err
}

// CreateOrGetOutbox inserts an outbox intent or returns the existing record matching SideEffectKey.
func (s *Store) CreateOrGetOutbox(ctx context.Context, o OutboxRecord) (OutboxRecord, bool, error) {
	now := s.nowStr()
	var out OutboxRecord
	var inserted bool
	err := s.withinTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT outbox_id, side_effect_key, task_id, operation, candidate_tree, target, status, result_json, created_at, updated_at
			FROM outbox WHERE side_effect_key = ?
		`, o.SideEffectKey).Scan(&out.OutboxID, &out.SideEffectKey, &out.TaskID, &out.Operation, &out.CandidateTree, &out.Target, &out.Status, &out.ResultJSON, &out.CreatedAt, &out.UpdatedAt)
		if err == nil {
			inserted = false
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		resJSON := o.ResultJSON
		if resJSON == "" {
			resJSON = "{}"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO outbox (outbox_id, side_effect_key, task_id, operation, candidate_tree, target, status, result_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, o.OutboxID, o.SideEffectKey, o.TaskID, o.Operation, o.CandidateTree, o.Target, o.Status, resJSON, now, now); err != nil {
			return err
		}
		o.ResultJSON = resJSON
		o.CreatedAt = now
		o.UpdatedAt = now
		out = o
		inserted = true
		return nil
	})
	return out, inserted, err
}

// MarkOutboxComplete updates status and serialized output on an existing outbox intent.
func (s *Store) MarkOutboxComplete(ctx context.Context, outboxID, status, resultJSON string) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		UPDATE outbox SET status = ?, result_json = ?, updated_at = ? WHERE outbox_id = ?
	`, status, resultJSON, now, outboxID)
	return err
}

// AppendAudit appends a redacted audit log event.
func (s *Store) AppendAudit(ctx context.Context, a AuditRecord) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit (audit_id, actor, action, target, before_ref, after_ref, result, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, a.AuditID, core.Redact(a.Actor), a.Action, a.Target, a.BeforeRef, a.AfterRef, a.Result, core.Redact(a.Message), now)
	return err
}

// ListAudit returns audit records targeting taskID (or all if target is empty).
func (s *Store) ListAudit(ctx context.Context, target string, limit int) ([]AuditRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if target == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT audit_id, actor, action, target, before_ref, after_ref, result, message, created_at
			FROM audit ORDER BY created_at ASC LIMIT ?
		`, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT audit_id, actor, action, target, before_ref, after_ref, result, message, created_at
			FROM audit WHERE target = ? ORDER BY created_at ASC LIMIT ?
		`, target, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditRecord
	for rows.Next() {
		var a AuditRecord
		if err := rows.Scan(&a.AuditID, &a.Actor, &a.Action, &a.Target, &a.BeforeRef, &a.AfterRef, &a.Result, &a.Message, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
