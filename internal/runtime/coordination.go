package runtime

import (
	"context"
	"fmt"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/knowledge"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// HealthStatus summarizes daemon/runtime operational health (§28).
type HealthStatus struct {
	Live         bool   `json:"live"`
	HomeDir      string `json:"homeDir"`
	PausedAll    bool   `json:"pausedAll"`
	PauseReason  string `json:"pauseReason,omitempty"`
	ActiveLeases int    `json:"activeLeases"`
	ActiveRuns   int    `json:"activeRuns"`
	SocketPath   string `json:"socketPath,omitempty"`
}

// Store returns the Service's durable SQLite store.
func (s *Service) Store() *state.Store { return s.store }

// Knowledge returns the Service's knowledge manager.
func (s *Service) Knowledge() *knowledge.Service { return s.knowledge }

// HomeDir returns the service state directory.
func (s *Service) HomeDir() string { return s.homeDir }

func (s *Service) registerRunCancel(runID string, cancel context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancels == nil {
		s.activeCancels = make(map[string]context.CancelFunc)
	}
	s.activeCancels[runID] = cancel
}

func (s *Service) unregisterRunCancel(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.activeCancels, runID)
}

// PauseAll halts new admission and external writes without terminating existing processes (§18, R18).
func (s *Service) PauseAll(ctx context.Context, reason string) error {
	if reason == "" {
		reason = "operator pause"
	}
	if err := s.store.SetDaemonPaused(ctx, true, reason); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID: "aud_" + uuid.NewString()[:10],
		Actor:   s.currentActor(),
		Action:  "pause-all",
		Target:  "global",
		Result:  "ok",
		Message: reason,
	})
	return nil
}

// ResumeAll clears global admission pause (§13).
func (s *Service) ResumeAll(ctx context.Context) error {
	if err := s.store.SetDaemonPaused(ctx, false, ""); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID: "aud_" + uuid.NewString()[:10],
		Actor:   s.currentActor(),
		Action:  "resume-all",
		Target:  "global",
		Result:  "ok",
		Message: "global admission resumed",
	})
	return nil
}

// CancelAll pauses admission and cancels every active execution context immediately (R18).
func (s *Service) CancelAll(ctx context.Context) (int, error) {
	if err := s.PauseAll(ctx, "cancelled all active runs"); err != nil {
		return 0, err
	}
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.activeCancels))
	for _, fn := range s.activeCancels {
		cancels = append(cancels, fn)
	}
	s.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	_, _ = s.store.RecoverAfterRestart(ctx)
	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID: "aud_" + uuid.NewString()[:10],
		Actor:   s.currentActor(),
		Action:  "cancel-all",
		Target:  "global",
		Result:  "ok",
		Message: fmt.Sprintf("cancelled %d active runs", len(cancels)),
	})
	return len(cancels), nil
}

// Recover fences stale leases, clears abandoned path locks, and reconciles interrupted executions after restart (§28).
func (s *Service) Recover(ctx context.Context) (int64, error) {
	n, err := s.store.RecoverAfterRestart(ctx)
	if err != nil {
		return 0, err
	}
	_ = s.store.AppendAudit(ctx, state.AuditRecord{
		AuditID: "aud_" + uuid.NewString()[:10],
		Actor:   s.currentActor(),
		Action:  "recover",
		Target:  "global",
		Result:  "ok",
		Message: fmt.Sprintf("recovered %d interrupted executions and cleared stale locks", n),
	})
	return n, nil
}

// InvalidateStaleEvidence checks current repository HEAD and marks evidence built on older commits invalid (R16, T16).
func (s *Service) InvalidateStaleEvidence(ctx context.Context, repoRoot string) (int64, error) {
	rep, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: repoRoot, Validator: s.validator})
	if err != nil {
		return 0, err
	}
	return s.store.InvalidateEvidenceForRepo(ctx, rep.RepoID, rep.BaseRev, "base revision advanced to "+rep.BaseRev)
}

// Health returns operational health status (§28).
func (s *Service) Health(ctx context.Context) (HealthStatus, error) {
	ds, err := s.store.GetDaemonState(ctx)
	if err != nil {
		return HealthStatus{}, err
	}
	leases, err := s.store.ActiveLeaseCount(ctx)
	if err != nil {
		return HealthStatus{}, err
	}
	s.mu.Lock()
	activeRuns := len(s.activeCancels)
	s.mu.Unlock()
	return HealthStatus{
		Live:         true,
		HomeDir:      s.homeDir,
		PausedAll:    ds.PausedAll,
		PauseReason:  ds.PauseReason,
		ActiveLeases: leases,
		ActiveRuns:   activeRuns,
		SocketPath:   ds.SocketPath,
	}, nil
}

var _ = core.ExitOK
