package state

import (
	"context"
	"database/sql"

	"github.com/RavaniRoshan/maintai/internal/core"
)

func (s *Store) AuthorizePublication(ctx context.Context, taskID, runID string, fencingToken int64) error {
	var valid int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM leases l
	 JOIN tasks t ON t.task_id=l.task_id JOIN grants g ON g.grant_id=t.grant_id JOIN daemon_state d ON d.id=1
	 WHERE l.task_id=? AND l.run_id=? AND l.fencing_token=? AND julianday(l.expires_at)>julianday(?)
	 AND d.paused_all=0 AND g.validity='active' AND julianday(g.expires_at)>julianday(?)
	 AND t.state NOT IN ('paused','terminal') AND t.source_kind='github'
	 AND EXISTS(SELECT 1 FROM json_each(g.permissions_json) WHERE value='publish')`, taskID, runID, fencingToken, s.nowStr(), s.nowStr()).Scan(&valid)
	if err != nil {
		return err
	}
	if valid != 1 {
		return core.AuthDenied("publication_authority_inactive", "publication requires a current execution lease and active publish grant")
	}
	return nil
}

// ApplyReviewCheckpoint updates review progress without racing an execution lease.
// Stale published evidence is invalidated in the same transaction.
func (s *Store) ApplyReviewCheckpoint(ctx context.Context, taskID string, expectedVersion int, next core.TaskState, checkpoint, staleReason string) error {
	return s.withinTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE tasks SET state=?,checkpoint_json=?,version=version+1,updated_at=?
		 WHERE task_id=? AND version=? AND state!='terminal'
		 AND NOT EXISTS(SELECT 1 FROM leases WHERE task_id=?)`, next, checkpoint, s.nowStr(), taskID, expectedVersion, taskID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return core.Blocked("review_version_conflict", "review task changed or holds an active execution lease")
		}
		if staleReason != "" {
			_, err = tx.ExecContext(ctx, `UPDATE evidence SET valid=0,invalidation_reason=? WHERE task_id=? AND valid=1`, staleReason, taskID)
		}
		return err
	})
}
