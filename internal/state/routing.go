package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/RavaniRoshan/maintai/internal/core"
)

type RoutingTask struct {
	PolicyDigest string
	ModelPin     string
	NoEscalation bool
}

func (s *Store) BindRoutingTask(ctx context.Context, taskID string, proposed RoutingTask) (RoutingTask, error) {
	err := s.withinTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO routing_tasks(task_id,policy_digest,model_pin,no_escalation)
			VALUES(?,?,?,?) ON CONFLICT(task_id) DO NOTHING`, taskID, proposed.PolicyDigest, proposed.ModelPin, proposed.NoEscalation); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT policy_digest,model_pin,no_escalation FROM routing_tasks WHERE task_id=?`, taskID).
			Scan(&proposed.PolicyDigest, &proposed.ModelPin, &proposed.NoEscalation)
	})
	return proposed, err
}

func (s *Store) RoutingTask(ctx context.Context, taskID string) (RoutingTask, bool, error) {
	var t RoutingTask
	err := s.db.QueryRowContext(ctx, `SELECT policy_digest,model_pin,no_escalation FROM routing_tasks WHERE task_id=?`, taskID).
		Scan(&t.PolicyDigest, &t.ModelPin, &t.NoEscalation)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

type InferenceAttempt struct {
	Ordinal      int    `json:"-"`
	RunID        string `json:"runId"`
	TaskID       string `json:"taskId"`
	Profile      string `json:"profile"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	Revision     string `json:"revision,omitempty"`
	PolicyDigest string `json:"policyDigest"`
	Reason       string `json:"reason"`
	ApprovedBy   string `json:"approvedBy,omitempty"`
	Outcome      string `json:"outcome"`
	CreatedAt    string `json:"createdAt"`
	FinishedAt   string `json:"finishedAt,omitempty"`
}

type InferenceCharge struct {
	Bucket string `json:"bucket"`
	Metric string `json:"metric"`
	Amount int64  `json:"reserved"`
	Limit  int64  `json:"limit,omitempty"`
	Actual *int64 `json:"actual"`
}

func (s *Store) ReserveInference(ctx context.Context, a InferenceAttempt, fence int64, charges []InferenceCharge) error {
	return s.reserveInferenceTx(ctx, a, &fence, charges)
}

func (s *Store) ReserveInferenceProbe(ctx context.Context, a InferenceAttempt, charges []InferenceCharge) error {
	return s.reserveInferenceTx(ctx, a, nil, charges)
}

func (s *Store) reserveInferenceTx(ctx context.Context, a InferenceAttempt, fence *int64, charges []InferenceCharge) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		if fence == nil {
			var paused bool
			if err := tx.QueryRowContext(ctx, `SELECT paused_all FROM daemon_state WHERE id=1`).Scan(&paused); err != nil {
				return err
			}
			if paused {
				return core.AuthDenied("inference_paused", "global inference admission is paused")
			}
		}
		if fence != nil {
			var valid int
			err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM leases l JOIN tasks t ON t.task_id=l.task_id
			 JOIN grants g ON g.grant_id=t.grant_id JOIN daemon_state d ON d.id=1
			 JOIN routing_tasks rt ON rt.task_id=t.task_id AND rt.policy_digest=?
			 WHERE l.task_id=? AND l.run_id=? AND l.fencing_token=? AND julianday(l.expires_at)>julianday(?)
			 AND d.paused_all=0 AND g.validity='active' AND julianday(g.expires_at)>julianday(?)
			 AND t.state NOT IN ('paused','terminal')`, a.PolicyDigest, a.TaskID, a.RunID, *fence, s.nowStr(), s.nowStr()).Scan(&valid)
			if err != nil {
				return err
			}
			if valid != 1 {
				return core.AuthDenied("inference_lease_denied", "inference grant, lease or admission is inactive")
			}
			var prior int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM inference_attempts WHERE task_id=?`, a.TaskID).Scan(&prior); err != nil {
				return err
			}
			if a.Ordinal != prior+1 {
				return core.AuthDenied("inference_attempt_changed", "route approval or attempt selection is stale")
			}
		}
		// Insert the intent before reading totals to acquire the SQLite write lock.
		if _, err := tx.ExecContext(ctx, `INSERT INTO inference_attempts(run_id,task_id,profile,model,provider,model_revision,policy_digest,reason,approved_by,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?)`, a.RunID, a.TaskID, a.Profile, a.Model, a.Provider, a.Revision, a.PolicyDigest, a.Reason, a.ApprovedBy, s.nowStr()); err != nil {
			return err
		}
		for _, charge := range charges {
			if charge.Limit > 0 {
				var used int64
				if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(COALESCE(actual,reserved)),0) FROM inference_charges WHERE bucket=? AND metric=?`,
					charge.Bucket, charge.Metric).Scan(&used); err != nil {
					return err
				}
				if used > charge.Limit || charge.Amount > charge.Limit-used {
					return core.ResourceLimit("inference_budget_exhausted", "insufficient "+charge.Metric+" budget in "+charge.Bucket)
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO inference_charges(run_id,bucket,metric,reserved) VALUES(?,?,?,?)`,
				a.RunID, charge.Bucket, charge.Metric, charge.Amount); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) SettleInference(ctx context.Context, runID, outcome string, actual map[string]int64) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE inference_attempts SET outcome=?,finished_at=? WHERE run_id=? AND finished_at=''`, outcome, s.nowStr(), runID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		for metric, value := range actual {
			if _, err := tx.ExecContext(ctx, `UPDATE inference_charges SET actual=? WHERE run_id=? AND metric=?`, value, runID, metric); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) InferenceAttempts(ctx context.Context, taskID string) ([]InferenceAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT run_id,task_id,profile,model,provider,model_revision,policy_digest,reason,approved_by,outcome,created_at,finished_at
	 FROM inference_attempts WHERE task_id=? ORDER BY rowid`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	attempts := []InferenceAttempt{}
	for rows.Next() {
		var a InferenceAttempt
		if err := rows.Scan(&a.RunID, &a.TaskID, &a.Profile, &a.Model, &a.Provider, &a.Revision, &a.PolicyDigest, &a.Reason, &a.ApprovedBy, &a.Outcome, &a.CreatedAt, &a.FinishedAt); err != nil {
			return nil, err
		}
		attempts = append(attempts, a)
	}
	return attempts, rows.Err()
}

func (s *Store) InferenceCharges(ctx context.Context, runID string) ([]InferenceCharge, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT bucket,metric,reserved,actual FROM inference_charges WHERE run_id=? ORDER BY bucket,metric`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var charges []InferenceCharge
	for rows.Next() {
		var c InferenceCharge
		if err := rows.Scan(&c.Bucket, &c.Metric, &c.Amount, &c.Actual); err != nil {
			return nil, err
		}
		charges = append(charges, c)
	}
	return charges, rows.Err()
}

func (s *Store) RecordInferenceOutcome(ctx context.Context, runID, outcome string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE inference_attempts SET outcome=? WHERE run_id=? AND finished_at!=''`, outcome, runID)
	return err
}

func (s *Store) RoutingDecisions(ctx context.Context, taskID string) ([]TaskEventRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,task_id,repo_id,run_id,event_type,payload_json,created_at FROM task_events
	 WHERE task_id=? AND event_type LIKE 'routing.%' ORDER BY seq LIMIT 500`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TaskEventRecord
	for rows.Next() {
		var row TaskEventRecord
		if err := rows.Scan(&row.Seq, &row.TaskID, &row.RepoID, &row.RunID, &row.EventType, &row.PayloadJSON, &row.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

type ModelObservation struct {
	Model   string
	Outcome string
	At      string
}

func (s *Store) ModelObservations(ctx context.Context, digest string) (map[string]ModelObservation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.model,a.outcome,a.finished_at FROM inference_attempts a
	 WHERE a.policy_digest=? AND a.finished_at!='' AND a.rowid=(SELECT MAX(b.rowid) FROM inference_attempts b
	  WHERE b.model=a.model AND b.policy_digest=a.policy_digest AND b.finished_at!='')`, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]ModelObservation)
	for rows.Next() {
		var obs ModelObservation
		if err := rows.Scan(&obs.Model, &obs.Outcome, &obs.At); err != nil {
			return nil, err
		}
		result[obs.Model] = obs
	}
	return result, rows.Err()
}

type RoutingPerformance struct {
	Profile                      string `json:"profile"`
	EntryModel                   string `json:"entryModel"`
	PolicyDigest                 string `json:"policyDigest"`
	Tasks                        int64  `json:"tasks"`
	Verified                     int64  `json:"verified"`
	FirstAttemptVerified         int64  `json:"firstAttemptVerified"`
	Attempts                     int64  `json:"attempts"`
	TasksWithUnknownCost         int64  `json:"tasksWithUnknownCost"`
	SettledCostMicrosUSD         int64  `json:"settledCostMicrosUSD"`
	CostPerVerifiedTaskMicrosUSD *int64 `json:"costPerVerifiedTaskMicrosUSD"`
}

// RoutingPerformanceForRepo attributes every attempt and its cost to the task's
// original route. Separate policy generations are kept as separate cohorts.
func (s *Store) RoutingPerformanceForRepo(ctx context.Context, repoID string) ([]RoutingPerformance, error) {
	rows, err := s.db.QueryContext(ctx, `WITH task_runs AS (
	 SELECT a.task_id, MIN(a.rowid) AS first_row, COUNT(*) AS attempts,
	        SUM(CASE WHEN c.actual IS NULL THEN 1 ELSE 0 END) AS unknown_cost,
	        COALESCE(SUM(c.actual),0) AS cost
	 FROM inference_attempts a JOIN tasks t ON t.task_id=a.task_id
	 LEFT JOIN inference_charges c ON c.run_id=a.run_id AND c.bucket='task:' || a.task_id AND c.metric='cost'
	 WHERE t.repo_id=? GROUP BY a.task_id
	), cohorts AS (
	 SELECT r.*, a.model, a.profile,a.policy_digest,
	        EXISTS(SELECT 1 FROM evidence e WHERE e.task_id=r.task_id AND e.valid=1 AND e.disposition='ready') AS verified
	 FROM task_runs r JOIN inference_attempts a ON a.rowid=r.first_row
	)
	SELECT profile,model,policy_digest,COUNT(*),SUM(verified),
	 SUM(CASE WHEN verified=1 AND attempts=1 THEN 1 ELSE 0 END),SUM(attempts),
	 SUM(CASE WHEN unknown_cost>0 THEN 1 ELSE 0 END),SUM(cost)
	FROM cohorts GROUP BY profile,model,policy_digest ORDER BY profile,model,policy_digest`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := []RoutingPerformance{}
	for rows.Next() {
		var report RoutingPerformance
		if err := rows.Scan(&report.Profile, &report.EntryModel, &report.PolicyDigest, &report.Tasks, &report.Verified,
			&report.FirstAttemptVerified, &report.Attempts, &report.TasksWithUnknownCost, &report.SettledCostMicrosUSD); err != nil {
			return nil, err
		}
		if report.Verified > 0 && report.TasksWithUnknownCost == 0 {
			mean := report.SettledCostMicrosUSD / report.Verified
			report.CostPerVerifiedTaskMicrosUSD = &mean
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

func (s *Store) ReauthorizeRoutingTask(ctx context.Context, task TaskRecord, oldDigest, newDigest, actor string) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE routing_tasks SET policy_digest=? WHERE task_id=? AND policy_digest=?
		 AND EXISTS(SELECT 1 FROM tasks WHERE task_id=? AND version=? AND state!='terminal')
		 AND NOT EXISTS(SELECT 1 FROM leases WHERE task_id=?)`, newDigest, task.TaskID, oldDigest, task.TaskID, task.Version, task.TaskID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return core.AuthDenied("routing_policy_version_conflict", "routing task changed or has an active lease")
		}
		payload, err := json.Marshal(map[string]string{"before": oldDigest, "after": newDigest, "actor": actor})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO task_events(task_id,repo_id,run_id,event_type,payload_json,created_at)
		 VALUES(?,?,'','routing.policy_authorized',?,?)`, task.TaskID, task.RepoID, string(payload), s.nowStr())
		return err
	})
}

// ReconcileInference records an operator confirmation that an uncertain request
// has stopped. Unverified cost and token usage continue to count at their bounds.
func (s *Store) ReconcileInference(ctx context.Context, taskID, runID, actor string) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE inference_attempts SET outcome='reconciled', finished_at=?
		  WHERE run_id=? AND task_id=? AND outcome IN ('unknown','uncertain')
		  AND NOT EXISTS(SELECT 1 FROM leases WHERE run_id=?)`, s.nowStr(), runID, taskID, runID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return core.Blocked("inference_reconciliation_denied", "the run is not uncertain or still has an execution lease")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inference_charges SET actual=0 WHERE run_id=? AND metric='slots'`, runID); err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]string{"actor": actor, "runId": runID, "reason": "operator-confirmed-stopped"})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO task_events(task_id,repo_id,run_id,event_type,payload_json,created_at)
		 VALUES(?,COALESCE((SELECT repo_id FROM tasks WHERE task_id=?),''),?,'routing.reconciled',?,?)`,
			taskID, taskID, runID, string(payload), s.nowStr())
		return err
	})
}
