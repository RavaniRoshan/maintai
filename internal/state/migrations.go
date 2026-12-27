package state

import (
	"context"
	"database/sql"
	"fmt"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_schema",
		sql: `
CREATE TABLE IF NOT EXISTS repositories (
	repo_id TEXT PRIMARY KEY,
	root_path TEXT NOT NULL,
	applied_generation INTEGER NOT NULL DEFAULT 0,
	policy_digest TEXT NOT NULL DEFAULT '',
	active_plan_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agents (
	repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	config_json TEXT NOT NULL,
	generation INTEGER NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (repo_id, name)
);

CREATE TABLE IF NOT EXISTS plans (
	plan_id TEXT PRIMARY KEY,
	repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
	base_rev TEXT NOT NULL,
	config_digest TEXT NOT NULL,
	generation INTEGER NOT NULL,
	plan_json TEXT NOT NULL,
	applied_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS grants (
	grant_id TEXT PRIMARY KEY,
	repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
	canonical_key TEXT NOT NULL,
	actor TEXT NOT NULL,
	source_kind TEXT NOT NULL,
	issue_snapshot TEXT NOT NULL,
	allowed_paths_json TEXT NOT NULL,
	permissions_json TEXT NOT NULL,
	max_seconds INTEGER NOT NULL,
	max_attempts INTEGER NOT NULL,
	max_revisions INTEGER NOT NULL,
	expires_at TEXT NOT NULL,
	validity TEXT NOT NULL,
	policy_rev TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
	event_id TEXT PRIMARY KEY,
	source_id TEXT NOT NULL,
	logical_key TEXT NOT NULL,
	payload_ref TEXT NOT NULL,
	received_at TEXT NOT NULL,
	status TEXT NOT NULL,
	UNIQUE(source_id, logical_key)
);

CREATE TABLE IF NOT EXISTS cursors (
	cursor_key TEXT PRIMARY KEY,
	cursor_value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
	task_id TEXT PRIMARY KEY,
	canonical_key TEXT NOT NULL,
	repo_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
	agent_name TEXT NOT NULL,
	source_kind TEXT NOT NULL,
	objective_snapshot TEXT NOT NULL,
	state TEXT NOT NULL,
	grant_id TEXT NOT NULL REFERENCES grants(grant_id),
	base_rev TEXT NOT NULL,
	remote_marker TEXT NOT NULL DEFAULT '',
	version INTEGER NOT NULL DEFAULT 1,
	checkpoint_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_active_canonical
	ON tasks(repo_id, canonical_key)
	WHERE state != 'terminal';

CREATE TABLE IF NOT EXISTS executions (
	run_id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL REFERENCES tasks(task_id) ON DELETE CASCADE,
	step TEXT NOT NULL,
	engine TEXT NOT NULL,
	fencing_token INTEGER NOT NULL,
	heartbeat_at TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	state TEXT NOT NULL,
	outcome TEXT NOT NULL DEFAULT '',
	workspace_path TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS leases (
	lease_key TEXT PRIMARY KEY,
	task_id TEXT NOT NULL UNIQUE REFERENCES tasks(task_id) ON DELETE CASCADE,
	run_id TEXT NOT NULL REFERENCES executions(run_id) ON DELETE CASCADE,
	fencing_token INTEGER NOT NULL,
	expires_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS evidence (
	evidence_id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL REFERENCES tasks(task_id) ON DELETE CASCADE,
	run_id TEXT NOT NULL REFERENCES executions(run_id) ON DELETE CASCADE,
	base_rev TEXT NOT NULL,
	candidate_tree TEXT NOT NULL,
	environment_ref TEXT NOT NULL,
	witness_ref TEXT NOT NULL,
	grade TEXT NOT NULL,
	disposition TEXT NOT NULL,
	valid INTEGER NOT NULL DEFAULT 1,
	invalidation_reason TEXT NOT NULL DEFAULT '',
	evidence_json TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS artifacts (
	artifact_id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS ledger (
	ledger_id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL REFERENCES tasks(task_id) ON DELETE CASCADE,
	run_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	reserved_seconds INTEGER NOT NULL DEFAULT 0,
	used_seconds INTEGER NOT NULL DEFAULT 0,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cost_micros_usd INTEGER,
	settled INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS outbox (
	outbox_id TEXT PRIMARY KEY,
	side_effect_key TEXT NOT NULL UNIQUE,
	task_id TEXT NOT NULL REFERENCES tasks(task_id) ON DELETE CASCADE,
	operation TEXT NOT NULL,
	candidate_tree TEXT NOT NULL,
	target TEXT NOT NULL,
	status TEXT NOT NULL,
	result_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS audit (
	audit_id TEXT PRIMARY KEY,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	before_ref TEXT NOT NULL DEFAULT '',
	after_ref TEXT NOT NULL DEFAULT '',
	result TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS idempotency_keys (
	key_id TEXT NOT NULL,
	actor TEXT NOT NULL,
	route TEXT NOT NULL,
	payload_digest TEXT NOT NULL,
	status_code INTEGER NOT NULL,
	response_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (key_id, actor, route)
);
`,
	},
	{
		version: 2,
		name:    "coordination_knowledge_daemon",
		sql: `
CREATE TABLE IF NOT EXISTS memories (
	memory_id TEXT PRIMARY KEY,
	repo_id TEXT NOT NULL,
	component TEXT NOT NULL,
	principal TEXT NOT NULL,
	data_class TEXT NOT NULL,
	model_dest TEXT NOT NULL,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL,
	source_ref TEXT NOT NULL,
	provenance_json TEXT NOT NULL DEFAULT '{}',
	superseded_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_memories_scope
	ON memories(repo_id, component, principal, data_class, model_dest);

CREATE TABLE IF NOT EXISTS skill_grants (
	skill_id TEXT PRIMARY KEY,
	repo_id TEXT NOT NULL,
	name TEXT NOT NULL,
	version TEXT NOT NULL,
	content_digest TEXT NOT NULL,
	allowed_tools_json TEXT NOT NULL,
	scope_paths_json TEXT NOT NULL,
	actor TEXT NOT NULL,
	status TEXT NOT NULL,
	granted_at TEXT NOT NULL,
	revoked_at TEXT NOT NULL DEFAULT '',
	UNIQUE(repo_id, name)
);

CREATE TABLE IF NOT EXISTS schedules (
	schedule_key TEXT PRIMARY KEY,
	repo_id TEXT NOT NULL,
	agent_name TEXT NOT NULL,
	cron_expr TEXT NOT NULL,
	last_run_at TEXT NOT NULL DEFAULT '',
	next_run_at TEXT NOT NULL DEFAULT '',
	paused INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS path_locks (
	repo_id TEXT NOT NULL,
	path_prefix TEXT NOT NULL,
	task_id TEXT NOT NULL,
	run_id TEXT NOT NULL,
	fencing_token INTEGER NOT NULL,
	expires_at TEXT NOT NULL,
	PRIMARY KEY (repo_id, path_prefix)
);

CREATE TABLE IF NOT EXISTS task_events (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL,
	repo_id TEXT NOT NULL,
	run_id TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS daemon_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	paused_all INTEGER NOT NULL DEFAULT 0,
	pause_reason TEXT NOT NULL DEFAULT '',
	active_pid INTEGER NOT NULL DEFAULT 0,
	socket_path TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

INSERT OR IGNORE INTO daemon_state (id, paused_all, pause_reason, active_pid, socket_path, started_at, updated_at)
VALUES (1, 0, '', 0, '', '', '');
`,
	},
	{
		version: 3,
		name:    "inference_admission",
		sql: `
CREATE TABLE routing_tasks (
	task_id TEXT PRIMARY KEY REFERENCES tasks(task_id) ON DELETE CASCADE,
	policy_digest TEXT NOT NULL,
	model_pin TEXT NOT NULL,
	no_escalation INTEGER NOT NULL
);
CREATE TABLE inference_attempts (
	run_id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL,
	profile TEXT NOT NULL,
	model TEXT NOT NULL,
	provider TEXT NOT NULL,
	model_revision TEXT NOT NULL,
	policy_digest TEXT NOT NULL,
	reason TEXT NOT NULL,
	approved_by TEXT NOT NULL,
	outcome TEXT NOT NULL DEFAULT 'unknown',
	created_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX inference_attempts_task ON inference_attempts(task_id, created_at);
CREATE TABLE inference_charges (
	run_id TEXT NOT NULL REFERENCES inference_attempts(run_id) ON DELETE CASCADE,
	bucket TEXT NOT NULL,
	metric TEXT NOT NULL,
	reserved INTEGER NOT NULL CHECK (reserved >= 0),
	actual INTEGER CHECK (actual >= 0),
	PRIMARY KEY(run_id,bucket,metric)
);
CREATE INDEX inference_charges_bucket ON inference_charges(bucket,metric);
`,
	},
}

func applyMigrations(ctx context.Context, db *sql.DB, now string) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("query schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, m.version, m.name, now); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
