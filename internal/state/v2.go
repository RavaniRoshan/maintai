package state

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

type TaskEventRecord struct {
	Seq         int64  `json:"seq"`
	TaskID      string `json:"taskId"`
	RepoID      string `json:"repoId"`
	RunID       string `json:"runId,omitempty"`
	EventType   string `json:"eventType"`
	PayloadJSON string `json:"payloadJson"`
	CreatedAt   string `json:"createdAt"`
}

type IdempotencyRecord struct {
	KeyID         string `json:"keyId"`
	Actor         string `json:"actor"`
	Route         string `json:"route"`
	PayloadDigest string `json:"payloadDigest"`
	StatusCode    int    `json:"statusCode"`
	ResponseJSON  string `json:"responseJson"`
	CreatedAt     string `json:"createdAt"`
}

type DaemonStateRecord struct {
	PausedAll   bool   `json:"pausedAll"`
	PauseReason string `json:"pauseReason"`
	ActivePID   int    `json:"activePid"`
	SocketPath  string `json:"socketPath"`
	StartedAt   string `json:"startedAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type MemoryRecord struct {
	MemoryID       string `json:"memoryId"`
	RepoID         string `json:"repoId"`
	Component      string `json:"component"`
	Principal      string `json:"principal"`
	DataClass      string `json:"dataClass"`
	ModelDest      string `json:"modelDest"`
	Kind           string `json:"kind"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	SourceRef      string `json:"sourceRef"`
	ProvenanceJSON string `json:"provenanceJson"`
	SupersededBy   string `json:"supersededBy"`
	ExpiresAt      string `json:"expiresAt"`
	CreatedAt      string `json:"createdAt"`
}

type SkillGrantRecord struct {
	SkillID       string   `json:"skillId"`
	RepoID        string   `json:"repoId"`
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	ContentDigest string   `json:"contentDigest"`
	AllowedTools  []string `json:"allowedTools"`
	ScopePaths    []string `json:"scopePaths"`
	Actor         string   `json:"actor"`
	Status        string   `json:"status"`
	GrantedAt     string   `json:"grantedAt"`
	RevokedAt     string   `json:"revokedAt"`
}

type ScheduleRecord struct {
	ScheduleKey string `json:"scheduleKey"`
	RepoID      string `json:"repoId"`
	AgentName   string `json:"agentName"`
	CronExpr    string `json:"cronExpr"`
	LastRunAt   string `json:"lastRunAt"`
	NextRunAt   string `json:"nextRunAt"`
	Paused      bool   `json:"paused"`
	UpdatedAt   string `json:"updatedAt"`
}

type EventRecord struct {
	EventID    string `json:"eventId"`
	SourceID   string `json:"sourceId"`
	LogicalKey string `json:"logicalKey"`
	PayloadRef string `json:"payloadRef"`
	ReceivedAt string `json:"receivedAt"`
	Status     string `json:"status"`
}

func pathMatchesPrefix(target, prefix string) bool {
	return target == prefix || strings.HasPrefix(target, prefix+"/")
}

// AcquirePathLocks acquires non-overlapping path prefix locks in sorted order for taskID (§23).
func (s *Store) AcquirePathLocks(ctx context.Context, repoID, taskID, runID string, fencingToken int64, prefixes []string, ttl time.Duration) error {
	if len(prefixes) == 0 {
		return nil
	}
	sorted := append([]string(nil), prefixes...)
	sort.Strings(sorted)
	nowTime := s.clock.Now().UTC()
	now := nowTime.Format(time.RFC3339Nano)
	exp := nowTime.Add(ttl).Format(time.RFC3339Nano)

	return s.withinTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM path_locks WHERE expires_at <= ?`, now); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT path_prefix, task_id FROM path_locks WHERE repo_id = ?`, repoID)
		if err != nil {
			return err
		}
		type locked struct {
			prefix string
			owner  string
		}
		var existing []locked
		for rows.Next() {
			var l locked
			if err := rows.Scan(&l.prefix, &l.owner); err != nil {
				_ = rows.Close()
				return err
			}
			existing = append(existing, l)
		}
		_ = rows.Close()

		for _, p := range sorted {
			for _, ex := range existing {
				if ex.owner == taskID {
					continue
				}
				if pathMatchesPrefix(p, ex.prefix) || pathMatchesPrefix(ex.prefix, p) {
					return core.Blocked("path_lock_conflict", fmt.Sprintf("path %q overlaps locked prefix %q owned by %s", p, ex.prefix, ex.owner))
				}
			}
		}

		for _, p := range sorted {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO path_locks (repo_id, path_prefix, task_id, run_id, fencing_token, expires_at)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT(repo_id, path_prefix) DO UPDATE SET
					task_id = excluded.task_id,
					run_id = excluded.run_id,
					fencing_token = excluded.fencing_token,
					expires_at = excluded.expires_at
			`, repoID, p, taskID, runID, fencingToken, exp); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReleasePathLocks removes all path locks held by taskID.
func (s *Store) ReleasePathLocks(ctx context.Context, taskID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM path_locks WHERE task_id = ?`, taskID)
	return err
}

// GetGrant fetches a grant by ID.
func (s *Store) GetGrant(ctx context.Context, grantID string) (GrantRecord, error) {
	var g GrantRecord
	var allowedRaw, permsRaw, expStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT grant_id, repo_id, canonical_key, actor, source_kind, issue_snapshot, allowed_paths_json, permissions_json,
		       max_seconds, max_attempts, max_revisions, expires_at, validity, policy_rev, created_at, updated_at
		FROM grants WHERE grant_id = ?
	`, grantID).Scan(&g.GrantID, &g.RepoID, &g.CanonicalKey, &g.Actor, &g.SourceKind, &g.IssueSnapshot,
		&allowedRaw, &permsRaw, &g.MaxSeconds, &g.MaxAttempts, &g.MaxRevisions, &expStr, &g.Validity, &g.PolicyRev, &g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return g, core.AuthDenied("grant_not_found", fmt.Sprintf("grant %q not found", grantID))
	}
	if err != nil {
		return g, err
	}
	_ = json.Unmarshal([]byte(allowedRaw), &g.AllowedPaths)
	_ = json.Unmarshal([]byte(permsRaw), &g.Permissions)
	g.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expStr)
	return g, nil
}

// UpdateGrantValidity transitions a grant's validity immediately (e.g. revoked on label removal).
func (s *Store) UpdateGrantValidity(ctx context.Context, grantID string, validity core.GrantValidity) error {
	now := s.nowStr()
	res, err := s.db.ExecContext(ctx, `UPDATE grants SET validity = ?, updated_at = ? WHERE grant_id = ?`, string(validity), now, grantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.InvalidInput("grant_not_found", fmt.Sprintf("grant %q not found", grantID))
	}
	return nil
}

// AppendTaskEvent stores a redacted structured task event for replay/streaming.
func (s *Store) AppendTaskEvent(ctx context.Context, taskID, repoID, runID, eventType, payloadJSON string) (int64, error) {
	now := s.nowStr()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO task_events (task_id, repo_id, run_id, event_type, payload_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, taskID, repoID, runID, eventType, core.Redact(payloadJSON), now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListTaskEvents paginates redacted events after cursor seq.
func (s *Store) ListTaskEvents(ctx context.Context, repoID string, after int64, limit int) ([]TaskEventRecord, int64, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if repoID == "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT seq, task_id, repo_id, run_id, event_type, payload_json, created_at
			FROM task_events WHERE seq > ? ORDER BY seq ASC LIMIT ?
		`, after, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT seq, task_id, repo_id, run_id, event_type, payload_json, created_at
			FROM task_events WHERE repo_id = ? AND seq > ? ORDER BY seq ASC LIMIT ?
		`, repoID, after, limit)
	}
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()

	var out []TaskEventRecord
	next := after
	for rows.Next() {
		var r TaskEventRecord
		if err := rows.Scan(&r.Seq, &r.TaskID, &r.RepoID, &r.RunID, &r.EventType, &r.PayloadJSON, &r.CreatedAt); err != nil {
			return nil, after, err
		}
		out = append(out, r)
		next = r.Seq
	}
	return out, next, rows.Err()
}

// CheckIdempotency checks for an existing response matching (keyID, actor, route) and rejects differing payloads.
func (s *Store) CheckIdempotency(ctx context.Context, keyID, actor, route, payloadDigest string) (IdempotencyRecord, bool, error) {
	var rec IdempotencyRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT key_id, actor, route, payload_digest, status_code, response_json, created_at
		FROM idempotency_keys WHERE key_id = ? AND actor = ? AND route = ?
	`, keyID, actor, route).Scan(&rec.KeyID, &rec.Actor, &rec.Route, &rec.PayloadDigest, &rec.StatusCode, &rec.ResponseJSON, &rec.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, false, nil
	}
	if err != nil {
		return rec, false, err
	}
	if rec.PayloadDigest != payloadDigest {
		return rec, true, core.Blocked("idempotency_conflict", "idempotency key reused with a different request payload")
	}
	return rec, true, nil
}

// SaveIdempotency records a mutating API response against its idempotency key.
func (s *Store) SaveIdempotency(ctx context.Context, rec IdempotencyRecord) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO idempotency_keys (key_id, actor, route, payload_digest, status_code, response_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key_id, actor, route) DO NOTHING
	`, rec.KeyID, rec.Actor, rec.Route, rec.PayloadDigest, rec.StatusCode, rec.ResponseJSON, now)
	return err
}

// SetDaemonPaused updates global admission pause status.
func (s *Store) SetDaemonPaused(ctx context.Context, paused bool, reason string) error {
	p := 0
	if paused {
		p = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE daemon_state SET paused_all = ?, pause_reason = ?, updated_at = ? WHERE id = 1`, p, reason, s.nowStr())
	return err
}

// SetDaemonRuntime records active daemon PID and socket path.
func (s *Store) SetDaemonRuntime(ctx context.Context, pid int, socketPath string) error {
	now := s.nowStr()
	_, err := s.db.ExecContext(ctx, `
		UPDATE daemon_state SET active_pid = ?, socket_path = ?, started_at = CASE WHEN ? > 0 THEN ? ELSE started_at END, updated_at = ? WHERE id = 1
	`, pid, socketPath, pid, now, now)
	return err
}

// GetDaemonState returns the singleton daemon state row.
func (s *Store) GetDaemonState(ctx context.Context) (DaemonStateRecord, error) {
	var d DaemonStateRecord
	var pausedInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT paused_all, pause_reason, active_pid, socket_path, started_at, updated_at
		FROM daemon_state WHERE id = 1
	`).Scan(&pausedInt, &d.PauseReason, &d.ActivePID, &d.SocketPath, &d.StartedAt, &d.UpdatedAt)
	d.PausedAll = pausedInt == 1
	return d, err
}

// InvalidateEvidenceForRepo marks stale evidence invalid when base revision advances.
func (s *Store) InvalidateEvidenceForRepo(ctx context.Context, repoID, currentBase, reason string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE evidence SET valid = 0, invalidation_reason = ?
		WHERE valid = 1 AND base_rev != ? AND task_id IN (SELECT task_id FROM tasks WHERE repo_id = ?)
	`, reason, currentBase, repoID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// HasEvent reports whether a source event with (sourceID, logicalKey) has already been recorded.
func (s *Store) HasEvent(ctx context.Context, sourceID, logicalKey string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM events WHERE source_id = ? AND logical_key = ? LIMIT 1
	`, sourceID, logicalKey).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RecordEventIfNew deduplicates incoming source events by (sourceID, logicalKey).
func (s *Store) RecordEventIfNew(ctx context.Context, ev EventRecord) (bool, error) {
	now := s.nowStr()
	res, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO events (event_id, source_id, logical_key, payload_ref, received_at, status)
		VALUES (?, ?, ?, ?, ?, ?)
	`, ev.EventID, ev.SourceID, ev.LogicalKey, ev.PayloadRef, now, ev.Status)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// GetCursor and SetCursor manage durable intake watermarks.
func (s *Store) GetCursor(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT cursor_value FROM cursors WHERE cursor_key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetCursor(ctx context.Context, key, val string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cursors (cursor_key, cursor_value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(cursor_key) DO UPDATE SET cursor_value = excluded.cursor_value, updated_at = excluded.updated_at
	`, key, val, s.nowStr())
	return err
}

// UpsertSchedule and GetSchedule track UTC cron routine last/next run times.
func (s *Store) UpsertSchedule(ctx context.Context, rec ScheduleRecord) error {
	paused := 0
	if rec.Paused {
		paused = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO schedules (schedule_key, repo_id, agent_name, cron_expr, last_run_at, next_run_at, paused, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(schedule_key) DO UPDATE SET
			cron_expr = excluded.cron_expr,
			last_run_at = CASE WHEN excluded.last_run_at != '' THEN excluded.last_run_at ELSE schedules.last_run_at END,
			next_run_at = CASE WHEN excluded.next_run_at != '' THEN excluded.next_run_at ELSE schedules.next_run_at END,
			paused = excluded.paused,
			updated_at = excluded.updated_at
	`, rec.ScheduleKey, rec.RepoID, rec.AgentName, rec.CronExpr, rec.LastRunAt, rec.NextRunAt, paused, s.nowStr())
	return err
}

func (s *Store) ListSchedules(ctx context.Context, repoID string) ([]ScheduleRecord, error) {
	var rows *sql.Rows
	var err error
	if repoID == "" {
		rows, err = s.db.QueryContext(ctx, `SELECT schedule_key, repo_id, agent_name, cron_expr, last_run_at, next_run_at, paused, updated_at FROM schedules ORDER BY schedule_key`)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT schedule_key, repo_id, agent_name, cron_expr, last_run_at, next_run_at, paused, updated_at FROM schedules WHERE repo_id = ? ORDER BY schedule_key`, repoID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScheduleRecord
	for rows.Next() {
		var r ScheduleRecord
		var p int
		if err := rows.Scan(&r.ScheduleKey, &r.RepoID, &r.AgentName, &r.CronExpr, &r.LastRunAt, &r.NextRunAt, &p, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Paused = p == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// Memory & Skill persistence helpers used by internal/knowledge.
func (s *Store) InsertMemory(ctx context.Context, m MemoryRecord) error {
	now := s.nowStr()
	if m.CreatedAt != "" {
		now = m.CreatedAt
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO memories (memory_id, repo_id, component, principal, data_class, model_dest, kind, title, body, source_ref, provenance_json, superseded_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, m.MemoryID, m.RepoID, m.Component, m.Principal, m.DataClass, m.ModelDest, m.Kind, core.Redact(m.Title), core.Redact(m.Body), m.SourceRef, m.ProvenanceJSON, m.SupersededBy, m.ExpiresAt, now)
	return err
}

func (s *Store) QueryMemories(ctx context.Context, repoID, component, principal, dataClass, modelDest string, limit int) ([]MemoryRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT memory_id, repo_id, component, principal, data_class, model_dest, kind, title, body, source_ref, provenance_json, superseded_by, expires_at, created_at
		FROM memories
		WHERE repo_id = ? AND component = ? AND principal = ? AND data_class = ? AND model_dest = ? AND superseded_by = '' AND kind != 'retracted'
		ORDER BY created_at DESC LIMIT ?
	`, repoID, component, principal, dataClass, modelDest, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MemoryRecord
	for rows.Next() {
		var m MemoryRecord
		if err := rows.Scan(&m.MemoryID, &m.RepoID, &m.Component, &m.Principal, &m.DataClass, &m.ModelDest, &m.Kind, &m.Title, &m.Body, &m.SourceRef, &m.ProvenanceJSON, &m.SupersededBy, &m.ExpiresAt, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) UpsertSkillGrant(ctx context.Context, g SkillGrantRecord) error {
	now := s.nowStr()
	toolsJSON, _ := json.Marshal(g.AllowedTools)
	scopeJSON, _ := json.Marshal(g.ScopePaths)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO skill_grants (skill_id, repo_id, name, version, content_digest, allowed_tools_json, scope_paths_json, actor, status, granted_at, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo_id, name) DO UPDATE SET
			skill_id = excluded.skill_id,
			version = excluded.version,
			content_digest = excluded.content_digest,
			allowed_tools_json = excluded.allowed_tools_json,
			scope_paths_json = excluded.scope_paths_json,
			actor = excluded.actor,
			status = excluded.status,
			granted_at = excluded.granted_at,
			revoked_at = excluded.revoked_at
	`, g.SkillID, g.RepoID, g.Name, g.Version, g.ContentDigest, string(toolsJSON), string(scopeJSON), g.Actor, g.Status, now, g.RevokedAt)
	return err
}

func (s *Store) GetSkillGrant(ctx context.Context, repoID, name string) (SkillGrantRecord, error) {
	var g SkillGrantRecord
	var toolsRaw, scopeRaw string
	err := s.db.QueryRowContext(ctx, `
		SELECT skill_id, repo_id, name, version, content_digest, allowed_tools_json, scope_paths_json, actor, status, granted_at, revoked_at
		FROM skill_grants WHERE repo_id = ? AND name = ?
	`, repoID, name).Scan(&g.SkillID, &g.RepoID, &g.Name, &g.Version, &g.ContentDigest, &toolsRaw, &scopeRaw, &g.Actor, &g.Status, &g.GrantedAt, &g.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return g, core.AuthDenied("skill_not_approved", fmt.Sprintf("skill %q has no trust grant", name))
	}
	if err != nil {
		return g, err
	}
	_ = json.Unmarshal([]byte(toolsRaw), &g.AllowedTools)
	_ = json.Unmarshal([]byte(scopeRaw), &g.ScopePaths)
	return g, nil
}

func (s *Store) MarkSkillGrantStale(ctx context.Context, repoID, name string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE skill_grants SET status = 'stale', revoked_at = ? WHERE repo_id = ? AND name = ?`, s.nowStr(), repoID, name)
	return err
}

// Ledger & Budget helpers for B14.
type TaskUsageTotals struct {
	ReservedSeconds    int
	UsedSeconds        int
	KnownCostMicrosUSD int64
	HasUnknownCost     bool
	Attempts           int
}

func (s *Store) ReserveBudget(ctx context.Context, ledgerID, taskID, runID string, reserveSeconds, maxTaskSeconds int, maxCostMicrosUSD int64) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		var usedSec, activeResSec int
		var unknownCount int
		var knownCost int64
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(used_seconds),0),
			       COALESCE(SUM(CASE WHEN settled = 0 THEN reserved_seconds ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN settled = 1 AND cost_micros_usd IS NOT NULL THEN cost_micros_usd ELSE 0 END), 0),
			       COALESCE(SUM(CASE WHEN cost_micros_usd IS NULL AND kind = 'adapter' THEN 1 ELSE 0 END), 0)
			FROM ledger WHERE task_id = ?
		`, taskID).Scan(&usedSec, &activeResSec, &knownCost, &unknownCount); err != nil {
			return err
		}
		if maxTaskSeconds > 0 && usedSec+activeResSec+reserveSeconds > maxTaskSeconds {
			return core.ResourceLimit("task_seconds_exhausted", fmt.Sprintf("taskSeconds budget exhausted (%d+%d+%d > %d)", usedSec, activeResSec, reserveSeconds, maxTaskSeconds))
		}
		if maxCostMicrosUSD > 0 {
			if unknownCount > 0 {
				return core.ResourceLimit("unknown_cost_blocks_ceiling", "hard cost ceiling cannot continue after unmetered/unknown cost run")
			}
			if knownCost >= maxCostMicrosUSD {
				return core.ResourceLimit("cost_ceiling_exhausted", fmt.Sprintf("cost ceiling exhausted (%d >= %d micros USD)", knownCost, maxCostMicrosUSD))
			}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO ledger (ledger_id, task_id, run_id, kind, reserved_seconds, used_seconds, settled, created_at)
			VALUES (?, ?, ?, 'reservation', ?, 0, 0, ?)
		`, ledgerID, taskID, runID, reserveSeconds, s.nowStr())
		return err
	})
}

func (s *Store) SettleReservation(ctx context.Context, taskID, runID string, usedSeconds, inTok, outTok int, costMicrosUSD *int64) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		_, _ = tx.ExecContext(ctx, `UPDATE ledger SET settled = 1 WHERE task_id = ? AND run_id = ? AND kind = 'reservation'`, taskID, runID)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO ledger (ledger_id, task_id, run_id, kind, reserved_seconds, used_seconds, input_tokens, output_tokens, cost_micros_usd, settled, created_at)
			VALUES (?, ?, ?, 'adapter', 0, ?, ?, ?, ?, 1, ?)
		`, "settle_"+runID, taskID, runID, usedSeconds, inTok, outTok, costMicrosUSD, s.nowStr())
		return err
	})
}

// ReleaseReservation closes an unused budget reservation when a run aborts before invoking an adapter.
func (s *Store) ReleaseReservation(ctx context.Context, taskID, runID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE ledger SET settled = 1, reserved_seconds = 0 WHERE task_id = ? AND run_id = ? AND kind = 'reservation'`, taskID, runID)
	return err
}

// RecoverAfterRestart fences stale leases, clears abandoned path locks, and marks orphaned running executions lost (R18, B14).
func (s *Store) RecoverAfterRestart(ctx context.Context) (int64, error) {
	now := s.nowStr()
	var recovered int64
	err := s.withinTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE executions SET state = ?, outcome = ?, summary = 'marked lost on service recovery', finished_at = ?
			WHERE state = ?
		`, string(core.ExecutionFinished), string(core.OutcomeLost), now, string(core.ExecutionRunning))
		if err != nil {
			return err
		}
		recovered, _ = res.RowsAffected()
		if _, err := tx.ExecContext(ctx, `DELETE FROM leases`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM path_locks`); err != nil {
			return err
		}
		return nil
	})
	return recovered, err
}

// UpdateTaskRemoteMarker records published remote PR/issue linkage without mutating state.
func (s *Store) UpdateTaskRemoteMarker(ctx context.Context, taskID, marker string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tasks SET remote_marker = ?, updated_at = ? WHERE task_id = ?`, marker, s.nowStr(), taskID)
	return err
}

// ActiveLeaseCount returns the number of active leases and global queue counts for health reporting.
func (s *Store) ActiveLeaseCount(ctx context.Context) (int, error) {
	var c int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM leases WHERE expires_at > ?`, s.nowStr()).Scan(&c)
	return c, err
}

// ListOutboxByStatus returns outbox records matching status (e.g., "in-flight" or "uncertain").
func (s *Store) ListOutboxByStatus(ctx context.Context, status string) ([]OutboxRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT outbox_id, side_effect_key, task_id, operation, candidate_tree, target, status, result_json, created_at, updated_at
		FROM outbox WHERE status = ? ORDER BY created_at ASC
	`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxRecord
	for rows.Next() {
		var o OutboxRecord
		if err := rows.Scan(&o.OutboxID, &o.SideEffectKey, &o.TaskID, &o.Operation, &o.CandidateTree, &o.Target, &o.Status, &o.ResultJSON, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
