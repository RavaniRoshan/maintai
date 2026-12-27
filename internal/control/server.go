package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

type ctxKeyActor struct{}

// DaemonServer exposes the §25 local API over an owner-only Unix domain socket.
type DaemonServer struct {
	svc             *runtime.Service
	socketPath      string
	logicalSockPath string
	lockFile        *os.File
	httpSrv         *http.Server
	baseCtx         context.Context
	cancelBase      context.CancelFunc
	wg              sync.WaitGroup
	shutdownOnce    sync.Once
}

// TaskDetailResponse is returned by GET /v1/tasks/{id}.
type TaskDetailResponse struct {
	Task       state.TaskRecord      `json:"task"`
	Evidence   *state.EvidenceRecord `json:"evidence,omitempty"`
	NextAction string                `json:"nextAction"`
}

// AcquireWriterLock acquires a non-blocking exclusive installation flock on `<homeDir>/writer.lock` (§11).
func AcquireWriterLock(homeDir string) (*os.File, error) {
	lockPath := filepath.Join(homeDir, "writer.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, core.Blocked("writer_lock_held", "another maintainer daemon or writer owns the installation lock")
	}
	return f, nil
}

// DaemonOptions configures optional daemon background tick timing.
type DaemonOptions struct {
	TickInterval time.Duration
}

// StartDaemonServer acquires the writer lock, recovers interrupted runs, binds an owner-only Unix
// socket with SO_PEERCRED verification, and serves the §25 HTTP/JSON API.
func StartDaemonServer(ctx context.Context, svc *runtime.Service) (*DaemonServer, error) {
	return StartDaemonServerWithOptions(ctx, svc, DaemonOptions{TickInterval: 30 * time.Second})
}

// StartDaemonServerWithOptions starts DaemonServer with explicit background schedule tick configuration.
func StartDaemonServerWithOptions(ctx context.Context, svc *runtime.Service, opts DaemonOptions) (*DaemonServer, error) {
	if svc == nil {
		return nil, core.InvalidInput("nil_service", "service is required")
	}
	tick := opts.TickInterval
	if tick <= 0 {
		tick = 30 * time.Second
	}
	lockFile, err := AcquireWriterLock(svc.HomeDir())
	if err != nil {
		return nil, err
	}
	if _, err := svc.Recover(ctx); err != nil {
		_ = lockFile.Close()
		return nil, err
	}

	logicalSock := filepath.Join(svc.HomeDir(), "maintainer.sock")
	sockPath := resolveBindSocketPath(svc.HomeDir())
	_ = os.Remove(logicalSock)
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = lockFile.Close()
		return nil, fmt.Errorf("listen unix socket %s: %w", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = lockFile.Close()
		return nil, err
	}
	if sockPath != logicalSock {
		_ = os.Symlink(sockPath, logicalSock)
	}

	_ = svc.Store().SetDaemonRuntime(ctx, os.Getpid(), sockPath)
	baseCtx, cancelBase := context.WithCancel(context.Background())

	s := &DaemonServer{
		svc:             svc,
		socketPath:      sockPath,
		logicalSockPath: logicalSock,
		lockFile:        lockFile,
		baseCtx:         baseCtx,
		cancelBase:      cancelBase,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("POST /v1/plans", s.withIdempotency("POST /v1/plans", s.handlePlans))
	mux.HandleFunc("POST /v1/applications", s.withIdempotency("POST /v1/applications", s.handleApplications))
	mux.HandleFunc("POST /v1/tasks", s.withIdempotency("POST /v1/tasks", s.handleCreateTask))
	mux.HandleFunc("GET /v1/tasks/{id}", s.handleGetTask)
	mux.HandleFunc("POST /v1/tasks/{id}/actions", s.withIdempotency("POST /v1/tasks/{id}/actions", s.handleTaskAction))
	mux.HandleFunc("GET /v1/events", s.handleListEvents)
	mux.HandleFunc("POST /v1/control", s.withIdempotency("POST /v1/control", s.handleControl))
	mux.HandleFunc("GET /v1/status", s.handleStatus)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("GET /v1/tasks/{id}/routing-performance", s.handleRoutingPerformance)
	mux.HandleFunc("POST /v1/models/test", s.withIdempotency("POST /v1/models/test", s.handleModelTest))
	mux.HandleFunc("GET /v1/tasks/{id}/logs", s.handleLogs)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ConnContext: func(c context.Context, nc net.Conn) context.Context {
			if pc, ok := nc.(*peerCheckedConn); ok {
				return context.WithValue(c, ctxKeyActor{}, pc.actor)
			}
			return c
		},
	}

	verifiedLn := &peerVerifiedListener{Listener: ln, expectedUID: uint32(os.Geteuid())}
	go func() {
		_ = s.httpSrv.Serve(verifiedLn)
	}()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		for {
			select {
			case <-s.baseCtx.Done():
				return
			case now := <-ticker.C:
				_, _ = s.svc.RunScheduleTick(s.baseCtx, now.UTC())
				reviewCtx, cancel := context.WithTimeout(s.baseCtx, min(tick, 10*time.Second))
				_ = s.svc.RefreshOpenReviews(reviewCtx)
				cancel()
			}
		}
	}()

	return s, nil
}

// SocketPath returns the path to the Unix domain socket.
func (s *DaemonServer) SocketPath() string { return s.socketPath }

// Done closes when the daemon server begins shutting down.
func (s *DaemonServer) Done() <-chan struct{} { return s.baseCtx.Done() }

// Shutdown gracefully drains HTTP connections, waits for active async workers, and releases the socket/lock.
func (s *DaemonServer) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.shutdownOnce.Do(func() {
		s.cancelBase()
		_ = s.httpSrv.Shutdown(ctx)
		s.wg.Wait()
		_ = s.svc.Store().SetDaemonRuntime(context.Background(), 0, "")
		_ = os.Remove(s.socketPath)
		if s.logicalSockPath != "" && s.logicalSockPath != s.socketPath {
			_ = os.Remove(s.logicalSockPath)
		}
		if s.lockFile != nil {
			_ = syscall.Flock(int(s.lockFile.Fd()), syscall.LOCK_UN)
			_ = s.lockFile.Close()
		}
	})
	return nil
}

type peerVerifiedListener struct {
	net.Listener
	expectedUID uint32
}

type peerCheckedConn struct {
	net.Conn
	actor string
}

func (l *peerVerifiedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		if !ok {
			_ = c.Close()
			continue
		}
		raw, err := uc.SyscallConn()
		if err != nil {
			_ = c.Close()
			continue
		}
		var ucred *unix.Ucred
		var credErr error
		_ = raw.Control(func(fd uintptr) {
			ucred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		})
		if credErr != nil || ucred == nil || ucred.Uid != l.expectedUID {
			_ = c.Close()
			continue
		}
		actor := fmt.Sprintf("local:uid:%d", ucred.Uid)
		if u := strings.TrimSpace(os.Getenv("USER")); u != "" {
			actor = "local:" + u
		}
		return &peerCheckedConn{Conn: c, actor: actor}, nil
	}
}

func actorFromRequest(r *http.Request) string {
	if v, ok := r.Context().Value(ctxKeyActor{}).(string); ok && v != "" {
		return v
	}
	return "local:operator"
}

func (s *DaemonServer) withIdempotency(route string, next func(http.ResponseWriter, *http.Request, []byte) (int, any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		corrID := r.Header.Get("X-Request-Id")
		if corrID == "" {
			corrID = "req_" + uuid.NewString()[:8]
		}
		// Reject user-supplied identity spoofing (§25).
		if r.Header.Get("X-Actor") != "" {
			writeAPIError(w, corrID, core.AuthDenied("spoofed_identity_rejected", "user-supplied X-Actor header is forbidden"))
			return
		}
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
		if err != nil {
			writeAPIError(w, corrID, core.InvalidInput("read_body_failed", err.Error()))
			return
		}
		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if idemKey == "" {
			writeAPIError(w, corrID, core.InvalidInput("missing_idempotency_key", "Idempotency-Key header is required"))
			return
		}

		actor := actorFromRequest(r)
		sum := sha256.Sum256(bodyBytes)
		digest := hex.EncodeToString(sum[:])

		if rec, found, err := s.svc.Store().CheckIdempotency(r.Context(), idemKey, actor, route, digest); err != nil {
			writeAPIError(w, corrID, err)
			return
		} else if found {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Idempotent-Replay", "true")
			w.WriteHeader(rec.StatusCode)
			_, _ = w.Write([]byte(rec.ResponseJSON))
			return
		}

		status, payload, handlerErr := next(w, r, bodyBytes)
		if handlerErr != nil {
			writeAPIError(w, corrID, handlerErr)
			return
		}
		b, _ := json.Marshal(payload)
		_ = s.svc.Store().SaveIdempotency(r.Context(), state.IdempotencyRecord{
			KeyID:         idemKey,
			Actor:         actor,
			Route:         route,
			PayloadDigest: digest,
			StatusCode:    status,
			ResponseJSON:  string(b),
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(b)
	}
}

func (s *DaemonServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	h, err := s.svc.Health(r.Context())
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, h)
}

func (s *DaemonServer) handlePlans(w http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	var req struct {
		RepoRoot string `json:"repoRoot"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	p, err := s.svc.Plan(r.Context(), req.RepoRoot)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, p, nil
}

func (s *DaemonServer) handleApplications(w http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	var req struct {
		RepoRoot string `json:"repoRoot"`
		PlanID   string `json:"planId"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	res, err := s.svc.Apply(r.Context(), req.RepoRoot, req.PlanID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, res, nil
}

func (s *DaemonServer) handleCreateTask(w http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	var req struct {
		RepoRoot     string `json:"repoRoot"`
		AgentName    string `json:"agentName"`
		FilePath     string `json:"filePath"`
		LocalText    string `json:"localText"`
		BareTarget   string `json:"bareTarget"`
		OutputDir    string `json:"outputDir"`
		Async        bool   `json:"async"`
		Model        string `json:"model"`
		NoEscalation bool   `json:"noEscalation"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	in := runtime.SolveInput{
		RepoRoot:   req.RepoRoot,
		AgentName:  req.AgentName,
		Actor:      actorFromRequest(r),
		FilePath:   req.FilePath,
		LocalText:  req.LocalText,
		BareTarget: req.BareTarget,
		OutputDir:  req.OutputDir,
		Model:      req.Model, NoEscalation: req.NoEscalation,
	}

	if req.Async {
		task, _, err := s.svc.PrepareLocalSolve(r.Context(), in)
		if err != nil {
			return 0, nil, err
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			_, _ = s.svc.ResumeTask(s.baseCtx, runtime.ResumeInput{
				RepoRoot:  in.RepoRoot,
				TaskID:    task.TaskID,
				Actor:     in.Actor,
				OutputDir: in.OutputDir,
			})
		}()
		return http.StatusAccepted, map[string]any{"taskId": task.TaskID, "state": task.State}, nil
	}

	res, err := s.svc.Solve(r.Context(), in)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, res, nil
}

func (s *DaemonServer) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := s.svc.Store().GetTask(r.Context(), id)
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	var evPtr *state.EvidenceRecord
	if ev, err := s.svc.Store().LatestEvidence(r.Context(), id); err == nil {
		evPtr = &ev
	}
	nextAction := "wait"
	if t.State == core.TaskTerminal {
		nextAction = "review"
	} else if t.State == core.TaskBlocked || t.State == core.TaskPaused {
		nextAction = "resume"
	}
	writeAPIJSON(w, http.StatusOK, TaskDetailResponse{Task: t, Evidence: evPtr, NextAction: nextAction})
}

func (s *DaemonServer) handleTaskAction(w http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	id := r.PathValue("id")
	var req struct {
		Action           string `json:"action"` // "pause", "cancel", "resume"
		ExpectedVersion  int    `json:"expectedVersion"`
		RepoRoot         string `json:"repoRoot"`
		OverrideEngine   string `json:"overrideEngine"`
		Model            string `json:"model"`
		ApproveModel     bool   `json:"approveModel"`
		RoutingPolicy    string `json:"routingPolicy"`
		RunID            string `json:"runId"`
		ConfirmedStopped bool   `json:"confirmedStopped"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	if req.Action == "reconcileInference" {
		if !req.ConfirmedStopped {
			return 0, nil, core.AuthDenied("inference_confirmation_required", "confirm that the provider request has stopped")
		}
		if err := s.svc.ReconcileInference(r.Context(), id, req.RunID, actorFromRequest(r)); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, map[string]string{"reconciledRun": req.RunID}, nil
	}
	t, err := s.svc.Store().GetTask(r.Context(), id)
	if err != nil {
		return 0, nil, err
	}
	if req.ExpectedVersion > 0 && t.Version != req.ExpectedVersion {
		return 0, nil, core.Blocked("task_version_conflict", fmt.Sprintf("expected version %d, got %d", req.ExpectedVersion, t.Version))
	}

	switch req.Action {
	case "refreshReview":
		result, err := s.svc.RefreshReview(r.Context(), id)
		return http.StatusOK, result, err
	case "pause":
		if err := s.svc.Store().UpdateTaskState(r.Context(), id, t.Version, core.TaskPaused, t.CheckpointJSON); err != nil {
			return 0, nil, err
		}
		updated, _ := s.svc.Store().GetTask(r.Context(), id)
		return http.StatusOK, updated, nil
	case "cancel":
		if err := s.svc.Store().UpdateTaskState(r.Context(), id, t.Version, core.TaskTerminal, `{"step":"cancelled"}`); err != nil {
			return 0, nil, err
		}
		updated, _ := s.svc.Store().GetTask(r.Context(), id)
		return http.StatusOK, updated, nil
	case "resume":
		res, err := s.svc.ResumeTask(r.Context(), runtime.ResumeInput{
			RepoRoot:       req.RepoRoot,
			TaskID:         id,
			OverrideEngine: req.OverrideEngine,
			Model:          req.Model, ApproveModel: req.ApproveModel, RoutingPolicy: req.RoutingPolicy,
			Actor: actorFromRequest(r),
		})
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, res, nil
	default:
		return 0, nil, core.InvalidInput("unknown_task_action", fmt.Sprintf("unsupported task action %q", req.Action))
	}
}

func (s *DaemonServer) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	repoID := q.Get("repoId")
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	evs, next, err := s.svc.Store().ListTaskEvents(r.Context(), repoID, after, limit)
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"events": evs, "nextCursor": next})
}

func (s *DaemonServer) handleControl(w http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	var req struct {
		Action string `json:"action"` // "pauseAll", "cancelAll", "resumeAdmission", "stop"
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	switch req.Action {
	case "pauseAll":
		if err := s.svc.PauseAll(r.Context(), req.Reason); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, map[string]any{"pausedAll": true}, nil
	case "cancelAll":
		n, err := s.svc.CancelAll(r.Context())
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, map[string]any{"pausedAll": true, "cancelledRuns": n}, nil
	case "resumeAdmission":
		if err := s.svc.ResumeAll(r.Context()); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, map[string]any{"pausedAll": false}, nil
	case "stop":
		go func() {
			time.Sleep(50 * time.Millisecond)
			_ = s.Shutdown(context.Background())
		}()
		return http.StatusOK, map[string]any{"stopping": true}, nil
	default:
		return 0, nil, core.InvalidInput("unknown_control_action", fmt.Sprintf("unsupported control action %q", req.Action))
	}
}

func (s *DaemonServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	res, err := s.svc.Status(r.Context(), repo)
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, res)
}

func (s *DaemonServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.svc.Logs(r.Context(), id)
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, res)
}

func writeAPIJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAPIError(w http.ResponseWriter, corrID string, err error) {
	if corrID == "" {
		corrID = "req_" + uuid.NewString()[:8]
	}
	status := http.StatusUnprocessableEntity
	code := "internal_error"
	retriable := false

	var ce *core.Error
	if errors.As(err, &ce) {
		code = ce.Code
		retriable = ce.Retriable
		switch ce.ExitCode {
		case core.ExitInvalidInput:
			status = http.StatusBadRequest
		case core.ExitAuthDenied:
			status = http.StatusForbidden
		case core.ExitMissingCapability:
			status = http.StatusUnprocessableEntity
		case core.ExitResourceLimit:
			status = http.StatusTooManyRequests
		case core.ExitUncertain:
			status = http.StatusServiceUnavailable
		case core.ExitBlocked:
			if strings.Contains(ce.Code, "conflict") || strings.Contains(ce.Code, "stale") {
				status = http.StatusConflict
			} else {
				status = http.StatusUnprocessableEntity
			}
		}
	}

	writeAPIJSON(w, status, map[string]any{
		"code":          code,
		"message":       core.Redact(err.Error()),
		"retriable":     retriable,
		"correlationId": corrID,
		"exitCode":      core.ExitCodeOf(err),
	})
}

var _ = bytes.NewReader
