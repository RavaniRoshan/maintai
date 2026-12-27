package control

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"syscall"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/knowledge"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/state"
)

// Build metadata populated via `-ldflags` at build time.
var (
	Version = "0.1.0-dev"
	Commit  = "unknown"
)

// RunCLI executes the `maintainer` CLI entrypoint and returns an exit code matching §13.
func RunCLI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	jsonOut, cleaned := extractJSONFlag(args)
	if len(cleaned) == 0 {
		printUsage(stderr)
		return core.ExitInvalidInput
	}

	sub := cleaned[0]
	subArgs := cleaned[1:]
	if sub == "-h" || sub == "--help" || sub == "help" {
		printUsage(stdout)
		return core.ExitOK
	}
	if sub == "version" || sub == "--version" || sub == "-v" {
		info := map[string]string{
			"version":   Version,
			"commit":    Commit,
			"goVersion": goruntime.Version(),
			"os":        goruntime.GOOS,
			"arch":      goruntime.GOARCH,
		}
		if jsonOut {
			return emitJSON(stdout, info)
		}
		fmt.Fprintf(stdout, "maintainer %s (%s %s/%s, %s)\n", info["version"], info["commit"], info["os"], info["arch"], info["goVersion"])
		return core.ExitOK
	}

	homeDir, err := runtime.DefaultHomeDir()
	if err != nil {
		return emitError(stdout, stderr, jsonOut, core.MissingCapability("home_dir_unavailable", err.Error()))
	}
	wd, err := os.Getwd()
	if err != nil {
		return emitError(stdout, stderr, jsonOut, core.WrapBlocked("getwd_failed", "cannot resolve working directory", err))
	}

	if sub == "daemon" {
		return cmdDaemon(ctx, homeDir, subArgs, stdout, stderr, jsonOut)
	}
	if sub == "backup" {
		return cmdBackup(ctx, homeDir, subArgs, stdout, stderr, jsonOut)
	}
	if sub == "bundle" {
		return cmdBundle(ctx, homeDir, subArgs, stdout, stderr, jsonOut)
	}

	// If an active daemon owns the installation lock, forward API commands over the Unix socket (§11).
	if sockPath, ok := IsDaemonResponsive(ctx, homeDir); ok {
		client := NewSocketClient(sockPath)
		switch sub {
		case "pause", "cancel", "resume", "plan", "apply", "solve", "status", "logs", "models", "routing", "review":
			if handled, code := tryDispatchOverSocket(ctx, client, wd, sub, subArgs, stdout, stderr, jsonOut); handled {
				return code
			}
		}
	}

	// Direct execution path acquires the single-writer installation lock (§11).
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	lockFile, err := AcquireWriterLock(homeDir)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	defer func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}()

	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	defer svc.Close()

	switch sub {
	case "init":
		return cmdInit(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "validate":
		return cmdValidate(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "plan":
		return cmdPlan(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "apply":
		return cmdApply(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "solve":
		return cmdSolve(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "status":
		return cmdStatus(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "logs":
		return cmdLogs(ctx, svc, subArgs, stdout, stderr, jsonOut)
	case "pause":
		return cmdPause(ctx, svc, subArgs, stdout, stderr, jsonOut)
	case "cancel":
		return cmdCancel(ctx, svc, subArgs, stdout, stderr, jsonOut)
	case "resume":
		return cmdResume(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	case "review":
		return cmdReview(ctx, svc, subArgs, stdout, stderr, jsonOut)
	case "models", "routing":
		return cmdRouting(ctx, svc, sub, subArgs, stdout, stderr, jsonOut)
	case "memory":
		return cmdMemory(ctx, svc, wd, subArgs, stdout, stderr, jsonOut)
	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_command", fmt.Sprintf("unknown subcommand %q", sub)))
	}
}

func tryDispatchOverSocket(ctx context.Context, client *SocketClient, wd, sub string, args []string, stdout, stderr io.Writer, jsonOut bool) (bool, int) {
	switch sub {
	case "review":
		return true, dispatchReview(ctx, client, args, stdout, stderr, jsonOut)
	case "models", "routing":
		return true, dispatchRouting(ctx, client, sub, args, stdout, stderr, jsonOut)
	case "pause":
		fs := newFlagSet("pause", stderr)
		all := fs.Bool("all", false, "pause all")
		reason := fs.String("reason", "operator pause", "reason")
		if err := fs.Parse(args); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if !*all {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_all_flag", "usage: maintainer pause --all"))
		}
		var out map[string]any
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/control", "", map[string]any{"action": "pauseAll", "reason": *reason}, &out); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, out)
		}
		fmt.Fprintln(stdout, "PAUSED all admission and external writes")
		return true, core.ExitOK

	case "cancel":
		fs := newFlagSet("cancel", stderr)
		all := fs.Bool("all", false, "cancel all")
		if err := fs.Parse(args); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if !*all {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_all_flag", "usage: maintainer cancel --all"))
		}
		var out map[string]any
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/control", "", map[string]any{"action": "cancelAll"}, &out); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, out)
		}
		fmt.Fprintln(stdout, "CANCELLED active executions")
		return true, core.ExitOK

	case "resume":
		fs := newFlagSet("resume", stderr)
		all := fs.Bool("all", false, "resume global admission")
		repo := fs.String("repo", wd, "repository path")
		engine := fs.String("engine", "", "override engine")
		model := fs.String("model", "", "select a model")
		approveModel := fs.Bool("approve-model", false, "approve a pending model and attempt")
		routingPolicy := fs.String("routing-policy", "", "authorize the reviewed routing policy digest")
		flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{"--repo": true, "--engine": true, "--model": true, "--routing-policy": true})
		if err := fs.Parse(flagArgs); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if *all {
			var out map[string]any
			if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/control", "", map[string]any{"action": "resumeAdmission"}, &out); err != nil {
				return true, emitError(stdout, stderr, jsonOut, err)
			}
			if jsonOut {
				return true, emitJSON(stdout, out)
			}
			fmt.Fprintln(stdout, "RESUMED global admission")
			return true, core.ExitOK
		}
		if len(posArgs) != 1 {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer resume [--all | <task-id>]"))
		}
		var out runtime.SolveResult
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks/"+posArgs[0]+"/actions", "", map[string]any{
			"action": "resume", "repoRoot": *repo, "overrideEngine": *engine, "model": *model, "approveModel": *approveModel, "routingPolicy": *routingPolicy,
		}, &out); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, out)
		}
		fmt.Fprintf(stdout, "Task %s resumed · %s · %s\n", out.Task.TaskID, out.Evidence.Grade, out.Evidence.Disposition)
		return true, core.ExitOK

	case "plan":
		fs := newFlagSet("plan", stderr)
		repo := fs.String("repo", wd, "repository path")
		if err := fs.Parse(args); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		var p inventory.PlanProposal
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/plans", "", map[string]any{"repoRoot": *repo}, &p); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, p)
		}
		fmt.Fprintf(stdout, "Plan %s (repo=%s base=%s gen=%d->%d ready=%t)\n", p.PlanID, p.RepoID, shortSHA(p.BaseRev), p.ActiveGeneration, p.NextGeneration, p.Ready)
		printRoutingPreview(stdout, p.Routes)
		return true, core.ExitOK

	case "apply":
		fs := newFlagSet("apply", stderr)
		repo := fs.String("repo", wd, "repository path")
		planID := fs.String("plan", "", "plan ID")
		if err := fs.Parse(args); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		var res runtime.ApplyResult
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/applications", "", map[string]any{"repoRoot": *repo, "planId": *planID}, &res); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "APPLIED plan=%s repo=%s generation=%d agents=%v\n", res.PlanID, res.RepoID, res.Generation, res.Agents)
		return true, core.ExitOK

	case "solve":
		fs := newFlagSet("solve", stderr)
		repo := fs.String("repo", wd, "repository path")
		agent := fs.String("agent", "", "agent name")
		file := fs.String("file", "", "local issue file")
		local := fs.String("local", "", "local text")
		outDir := fs.String("out", "", "bundle output dir")
		model := fs.String("model", "", "pin a model")
		noEscalation := fs.Bool("no-escalation", false, "disable automatic model switching")
		async := fs.Bool("async", false, "submit asynchronously to daemon")
		flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{
			"--repo": true, "--agent": true, "--file": true, "--local": true, "--out": true, "--model": true,
		})
		if err := fs.Parse(flagArgs); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		req := map[string]any{
			"repoRoot":   *repo,
			"agentName":  *agent,
			"filePath":   *file,
			"localText":  *local,
			"bareTarget": strings.Join(posArgs, " "),
			"outputDir":  *outDir,
			"async":      *async,
			"model":      *model, "noEscalation": *noEscalation,
		}
		if *async {
			var acc map[string]any
			if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "", req, &acc); err != nil {
				return true, emitError(stdout, stderr, jsonOut, err)
			}
			if jsonOut {
				return true, emitJSON(stdout, acc)
			}
			fmt.Fprintf(stdout, "ACCEPTED taskId=%v state=%v\n", acc["taskId"], acc["state"])
			return true, core.ExitOK
		}
		var res runtime.SolveResult
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks", "", req, &res); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "Task %s · %s · %s\nBundle: %s\n", res.Task.TaskID, res.Evidence.Grade, res.Evidence.Disposition, res.Bundle.OutputDir)
		return true, core.ExitOK

	case "status":
		fs := newFlagSet("status", stderr)
		repo := fs.String("repo", wd, "repository path")
		if err := fs.Parse(args); err != nil {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		var res runtime.StatusResult
		if _, err := client.DoJSON(ctx, http.MethodGet, "/v1/status?repo="+*repo, "", nil, &res); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "Home: %s (daemon active)\nTasks: %d\n", res.HomeDir, len(res.Tasks))
		for _, t := range res.Tasks {
			fmt.Fprintf(stdout, "  %s  %-12s  agent=%s  base=%s\n", t.TaskID, t.State, t.AgentName, shortSHA(t.BaseRev))
		}
		return true, core.ExitOK

	case "logs":
		_, posArgs := splitFlagsAndPositionals(args, map[string]bool{})
		if len(posArgs) != 1 {
			return true, emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer logs <task-id>"))
		}
		var res runtime.LogsResult
		if _, err := client.DoJSON(ctx, http.MethodGet, "/v1/tasks/"+posArgs[0]+"/logs", "", nil, &res); err != nil {
			return true, emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return true, emitJSON(stdout, res)
		}
		fmt.Fprintf(stdout, "Task %s (%s)\n", res.Task.TaskID, res.Task.State)
		for _, a := range res.Audit {
			fmt.Fprintf(stdout, "  %s  %-8s  %-8s  %s\n", a.CreatedAt, a.Action, a.Result, a.Message)
		}
		return true, core.ExitOK
	}
	return false, 0
}

func cmdDaemon(ctx context.Context, homeDir string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	if len(args) == 0 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_daemon_action", "usage: maintainer daemon start|stop|health"))
	}
	action := args[0]
	rest := args[1:]
	switch action {
	case "start":
		fs := newFlagSet("daemon start", stderr)
		fg := fs.Bool("foreground", true, "run daemon in foreground")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if !*fg {
			_ = os.MkdirAll(homeDir, 0o700)
			exe, err := os.Executable()
			if err != nil {
				return emitError(stdout, stderr, jsonOut, err)
			}
			cmd := exec.Command(exe, "daemon", "start", "--foreground=true")
			cmd.Env = append(os.Environ(), "MAINTAINER_HOME="+homeDir)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			logPath := filepath.Join(homeDir, "daemon.log")
			if logF, logErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); logErr == nil {
				cmd.Stdout = logF
				cmd.Stderr = logF
				defer logF.Close()
			}
			if devNull, devErr := os.OpenFile(os.DevNull, os.O_RDONLY, 0); devErr == nil {
				cmd.Stdin = devNull
				defer devNull.Close()
			}
			if err := cmd.Start(); err != nil {
				return emitError(stdout, stderr, jsonOut, err)
			}
			deadline := time.Now().Add(8 * time.Second)
			for time.Now().Before(deadline) {
				if sock, ok := IsDaemonResponsive(ctx, homeDir); ok {
					if jsonOut {
						return emitJSON(stdout, map[string]any{"started": true, "pid": cmd.Process.Pid, "socket": sock})
					}
					fmt.Fprintf(stdout, "DAEMON started pid=%d socket=%s\n", cmd.Process.Pid, sock)
					return core.ExitOK
				}
				time.Sleep(100 * time.Millisecond)
			}
			detail := ""
			if b, rErr := os.ReadFile(logPath); rErr == nil && len(b) > 0 {
				detail = " (" + strings.TrimSpace(string(b)) + ")"
			}
			return emitError(stdout, stderr, jsonOut, core.Blocked("daemon_start_timeout", "daemon did not respond on socket in time"+detail))
		}

		svc, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		defer svc.Close()
		srv, err := StartDaemonServer(ctx, svc)
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		select {
		case <-sigCtx.Done():
		case <-srv.Done():
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return core.ExitOK

	case "stop":
		sock, ok := IsDaemonResponsive(ctx, homeDir)
		if !ok {
			return emitError(stdout, stderr, jsonOut, core.MissingCapability("daemon_not_running", "no responsive daemon socket found"))
		}
		client := NewSocketClient(sock)
		var out map[string]any
		if _, err := client.DoJSON(ctx, http.MethodPost, "/v1/control", "", map[string]any{"action": "stop"}, &out); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, out)
		}
		fmt.Fprintln(stdout, "DAEMON stopping")
		return core.ExitOK

	case "health":
		sock, ok := IsDaemonResponsive(ctx, homeDir)
		if !ok {
			return emitError(stdout, stderr, jsonOut, core.MissingCapability("daemon_not_running", "daemon is not running"))
		}
		client := NewSocketClient(sock)
		var h runtime.HealthStatus
		if _, err := client.DoJSON(ctx, http.MethodGet, "/v1/health", "", nil, &h); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, h)
		}
		fmt.Fprintf(stdout, "LIVE paused=%t leases=%d runs=%d socket=%s\n", h.PausedAll, h.ActiveLeases, h.ActiveRuns, h.SocketPath)
		return core.ExitOK

	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_daemon_action", fmt.Sprintf("unknown daemon action %q", action)))
	}
}

func cmdPause(ctx context.Context, svc *runtime.Service, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("pause", stderr)
	all := fs.Bool("all", false, "pause global admission")
	reason := fs.String("reason", "operator pause", "pause reason")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	if !*all {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_all_flag", "usage: maintainer pause --all"))
	}
	if err := svc.PauseAll(ctx, *reason); err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, map[string]any{"pausedAll": true, "reason": *reason})
	}
	fmt.Fprintln(stdout, "PAUSED all admission")
	return core.ExitOK
}

func cmdCancel(ctx context.Context, svc *runtime.Service, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("cancel", stderr)
	all := fs.Bool("all", false, "cancel all active executions")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	if !*all {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_all_flag", "usage: maintainer cancel --all"))
	}
	n, err := svc.CancelAll(ctx)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, map[string]any{"pausedAll": true, "cancelledRuns": n})
	}
	fmt.Fprintf(stdout, "CANCELLED %d active runs\n", n)
	return core.ExitOK
}

func cmdResume(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("resume", stderr)
	all := fs.Bool("all", false, "resume global admission")
	repo := fs.String("repo", wd, "repository path")
	engine := fs.String("engine", "", "override engine")
	model := fs.String("model", "", "select a model")
	approveModel := fs.Bool("approve-model", false, "approve a pending model and attempt")
	routingPolicy := fs.String("routing-policy", "", "authorize the reviewed routing policy digest")
	flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{"--repo": true, "--engine": true, "--model": true, "--routing-policy": true})
	if err := fs.Parse(flagArgs); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	if *all {
		if err := svc.ResumeAll(ctx); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, map[string]any{"pausedAll": false})
		}
		fmt.Fprintln(stdout, "RESUMED global admission")
		return core.ExitOK
	}
	if len(posArgs) != 1 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer resume [--all | <task-id>]"))
	}
	res, err := svc.ResumeTask(ctx, runtime.ResumeInput{
		RepoRoot:       *repo,
		TaskID:         posArgs[0],
		OverrideEngine: *engine,
		Model:          *model, ApproveModel: *approveModel, RoutingPolicy: *routingPolicy,
	})
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "Task %s resumed · %s · %s\n", res.Task.TaskID, res.Evidence.Grade, res.Evidence.Disposition)
	return core.ExitOK
}

func cmdMemory(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	if len(args) == 0 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_memory_action", "usage: maintainer memory list|export|approve-skill"))
	}
	action := args[0]
	rest := args[1:]
	switch action {
	case "list":
		fs := newFlagSet("memory list", stderr)
		repo := fs.String("repo", wd, "repository path")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		docs, err := svc.Knowledge().DiscoverApprovedKnowledge(*repo)
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		skills, err := svc.Knowledge().DiscoverSkills(ctx, "", *repo)
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		payload := map[string]any{"approvedKnowledge": docs, "skills": skills}
		if jsonOut {
			return emitJSON(stdout, payload)
		}
		fmt.Fprintf(stdout, "Knowledge: %d approved docs, %d skills\n", len(docs), len(skills))
		return core.ExitOK

	case "export":
		fs := newFlagSet("memory export", stderr)
		repo := fs.String("repo", wd, "repository path")
		outDir := fs.String("out", "", "export output directory")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if err := svc.Knowledge().ExportPortableKnowledge(*repo, *outDir); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, map[string]any{"exported": true, "outDir": *outDir})
		}
		fmt.Fprintf(stdout, "Exported portable knowledge to %s\n", *outDir)
		return core.ExitOK

	case "approve-skill":
		fs := newFlagSet("memory approve-skill", stderr)
		repo := fs.String("repo", wd, "repository path")
		skillDir := fs.String("skill", "", "skill directory path")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		rep, err := inventory.DiscoverRepository(ctx, inventory.DiscoverInput{RepoRoot: *repo})
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		grant, err := svc.Knowledge().ApproveSkill(ctx, rep.RepoID, *skillDir, "local:operator")
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, grant)
		}
		fmt.Fprintf(stdout, "APPROVED skill %s digest=%s\n", grant.Name, grant.ContentDigest)
		return core.ExitOK

	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_memory_action", fmt.Sprintf("unknown memory action %q", action)))
	}
}

func cmdBackup(ctx context.Context, homeDir string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	if len(args) == 0 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_backup_action", "usage: maintainer backup create|restore"))
	}
	action := args[0]
	rest := args[1:]
	switch action {
	case "create":
		fs := newFlagSet("backup create", stderr)
		outDir := fs.String("out", "", "backup output directory")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		svc, err := runtime.NewService(ctx, homeDir, nil)
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		defer svc.Close()
		if err := svc.Store().Backup(ctx, *outDir); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, map[string]any{"backupDir": *outDir, "ok": true})
		}
		fmt.Fprintf(stdout, "Backup created at %s\n", *outDir)
		return core.ExitOK

	case "restore":
		fs := newFlagSet("backup restore", stderr)
		fromDir := fs.String("from", "", "backup directory")
		targetHome := fs.String("home", "", "restored MAINTAINER_HOME directory")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if *fromDir == "" || *targetHome == "" {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_restore_args", "usage: maintainer backup restore --from DIR --home DIR"))
		}
		st, err := state.RestoreBackup(ctx, *fromDir, filepath.Join(*targetHome, "state.db"), filepath.Join(*targetHome, "artifacts"), core.RealClock{})
		if err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		defer st.Close()
		ds, _ := st.GetDaemonState(ctx)
		if jsonOut {
			return emitJSON(stdout, map[string]any{"restoredHome": *targetHome, "pausedAll": ds.PausedAll})
		}
		fmt.Fprintf(stdout, "Restored into %s (pausedAll=%t)\n", *targetHome, ds.PausedAll)
		return core.ExitOK

	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_backup_action", fmt.Sprintf("unknown backup action %q", action)))
	}
}

func cmdBundle(ctx context.Context, homeDir string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	if len(args) == 0 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_bundle_action", "usage: maintainer bundle export|verify"))
	}
	action := args[0]
	rest := args[1:]
	svc, err := runtime.NewService(ctx, homeDir, nil)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	defer svc.Close()

	switch action {
	case "export":
		fs := newFlagSet("bundle export", stderr)
		outDir := fs.String("out", "", "offline kit output directory")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if err := svc.ExportOfflineKit(ctx, *outDir); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, map[string]any{"kitDir": *outDir, "ok": true})
		}
		fmt.Fprintf(stdout, "Exported offline bundle to %s\n", *outDir)
		return core.ExitOK

	case "verify":
		fs := newFlagSet("bundle verify", stderr)
		fromDir := fs.String("from", "", "offline kit directory")
		if err := fs.Parse(rest); err != nil {
			return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
		}
		if err := svc.VerifyOfflineKit(ctx, *fromDir); err != nil {
			return emitError(stdout, stderr, jsonOut, err)
		}
		if jsonOut {
			return emitJSON(stdout, map[string]any{"kitDir": *fromDir, "verified": true})
		}
		fmt.Fprintf(stdout, "Verified offline bundle %s\n", *fromDir)
		return core.ExitOK

	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_bundle_action", fmt.Sprintf("unknown bundle action %q", action)))
	}
}

func cmdInit(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("init", stderr)
	repo := fs.String("repo", wd, "repository path")
	exportPath := fs.String("export", "", "export manifest path")
	force := fs.Bool("force", false, "overwrite existing export")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	rep, err := svc.Init(ctx, *repo, *exportPath, *force)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, rep)
	}
	fmt.Fprintf(stdout, "%-14s %s detected (base %s)\n", rep.CandidateManifest.Metadata.Name, rep.Stack, shortSHA(rep.BaseRev))
	for _, c := range rep.Capabilities {
		fmt.Fprintf(stdout, "%-14s %s (%s)\n", strings.ToUpper(c.Status), c.Name, c.Detail)
	}
	fmt.Fprintf(stdout, "Plan           %s (ready=%t, blockers=%d)\n", rep.Plan.PlanID, rep.Plan.Ready, len(rep.Plan.Blockers))
	return core.ExitOK
}

func cmdValidate(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("validate", stderr)
	repo := fs.String("repo", wd, "repository path")
	file := fs.String("file", "", "manifest path")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	res, err := svc.Validate(ctx, *repo, *file)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "VALID: %s (%d agents, installationChecked=%t)\n", res.ManifestPath, res.AgentCount, res.InstallationChecked)
	return core.ExitOK
}

func cmdPlan(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("plan", stderr)
	repo := fs.String("repo", wd, "repository path")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	p, err := svc.Plan(ctx, *repo)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, p)
	}
	fmt.Fprintf(stdout, "Plan %s (repo=%s base=%s gen=%d->%d ready=%t)\n", p.PlanID, p.RepoID, shortSHA(p.BaseRev), p.ActiveGeneration, p.NextGeneration, p.Ready)
	printRoutingPreview(stdout, p.Routes)
	if len(p.Blockers) > 0 {
		fmt.Fprintf(stdout, "Blockers: %s\n", strings.Join(p.Blockers, "; "))
	}
	return core.ExitOK
}

func cmdApply(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("apply", stderr)
	repo := fs.String("repo", wd, "repository path")
	planID := fs.String("plan", "", "plan ID to apply")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	res, err := svc.Apply(ctx, *repo, *planID)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "APPLIED plan=%s repo=%s generation=%d agents=%v\n", res.PlanID, res.RepoID, res.Generation, res.Agents)
	return core.ExitOK
}

func cmdSolve(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("solve", stderr)
	repo := fs.String("repo", wd, "repository path")
	agent := fs.String("agent", "", "agent name")
	file := fs.String("file", "", "local issue file path")
	local := fs.String("local", "", "local task text")
	outDir := fs.String("out", "", "bundle output directory")

	model := fs.String("model", "", "pin a model")
	noEscalation := fs.Bool("no-escalation", false, "disable automatic model switching")

	flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{
		"--repo": true, "--agent": true, "--file": true, "--local": true, "--out": true, "--model": true,
	})
	if err := fs.Parse(flagArgs); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	bare := ""
	if len(posArgs) > 0 {
		bare = strings.Join(posArgs, " ")
	}

	res, err := svc.Solve(ctx, runtime.SolveInput{
		RepoRoot:   *repo,
		AgentName:  *agent,
		FilePath:   *file,
		LocalText:  *local,
		BareTarget: bare,
		Model:      *model, NoEscalation: *noEscalation,
		OutputDir: *outDir,
	})
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "Task %s · %s · %s\nBundle: %s\n", res.Task.TaskID, res.Evidence.Grade, res.Evidence.Disposition, res.Bundle.OutputDir)
	return core.ExitOK
}

func cmdStatus(ctx context.Context, svc *runtime.Service, wd string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("status", stderr)
	repo := fs.String("repo", wd, "repository path")
	if err := fs.Parse(args); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	res, err := svc.Status(ctx, *repo)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "Home: %s\nTasks: %d\n", res.HomeDir, len(res.Tasks))
	for _, t := range res.Tasks {
		fmt.Fprintf(stdout, "  %s  %-12s  agent=%s  base=%s\n", t.TaskID, t.State, t.AgentName, shortSHA(t.BaseRev))
	}
	return core.ExitOK
}

func cmdLogs(ctx context.Context, svc *runtime.Service, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	fs := newFlagSet("logs", stderr)
	flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{})
	if err := fs.Parse(flagArgs); err != nil {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("invalid_flags", err.Error()))
	}
	if len(posArgs) != 1 {
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer logs <task-id>"))
	}
	res, err := svc.Logs(ctx, posArgs[0])
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "Task %s (%s)\n", res.Task.TaskID, res.Task.State)
	for _, a := range res.Audit {
		fmt.Fprintf(stdout, "  %s  %-8s  %-8s  %s\n", a.CreatedAt, a.Action, a.Result, a.Message)
	}
	return core.ExitOK
}

func extractJSONFlag(args []string) (bool, []string) {
	jsonOut := false
	out := make([]string, 0, len(args))
	stop := false
	for _, a := range args {
		if a == "--" {
			stop = true
			out = append(out, a)
			continue
		}
		if !stop && a == "--json" {
			jsonOut = true
			continue
		}
		out = append(out, a)
	}
	return jsonOut, out
}

func splitFlagsAndPositionals(args []string, valueFlags map[string]bool) (flags []string, positionals []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			name := strings.SplitN(a, "=", 2)[0]
			if valueFlags[name] && !strings.Contains(a, "=") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		positionals = append(positionals, a)
	}
	return flags, positionals
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func emitJSON(stdout io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return core.ExitOK
}

func emitError(stdout, stderr io.Writer, jsonOut bool, err error) int {
	code := core.ExitCodeOf(err)
	if jsonOut {
		payload := map[string]any{
			"error": map[string]any{
				"code":     errorCode(err),
				"message":  core.Redact(err.Error()),
				"exitCode": code,
			},
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return code
	}
	fmt.Fprintf(stderr, "error: %s\n", core.Redact(err.Error()))
	return code
}

func errorCode(err error) string {
	if ce, ok := err.(*core.Error); ok {
		return ce.Code
	}
	return "internal_error"
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `maintainer — autonomous software maintenance runtime

Usage:
  maintainer [--json] <command> [flags]

Commands:
  init       Discover repository capabilities and save local proposal
  validate   Validate manifest and policy bindings without remote calls
  plan       Generate deterministic plan preview
  apply      Register validated plan in local state
  solve      Execute bounded maintenance repair (--file PATH | --local TEXT)
  daemon     Manage local background daemon (start|stop|health)
  pause      Pause global admission and external writes (--all)
  cancel     Cancel active execution trees (--all)
  resume     Resume global admission (--all) or a task (<task-id>)
  status     Show registration, task history, and evidence summary
  logs       Show redacted audit logs for a task
  review     Refresh a tracked pull request and check for revision signals
  models     List, inspect or explicitly test model bindings
  routing    Validate routing or explain a task decision
  memory     Inspect, export, or approve portable knowledge and skills
  backup     Create or restore consistent state backups (create|restore)
  bundle     Export or verify disconnected offline bundles (export|verify)
  version    Print version, commit, and target OS/architecture`)
}

var _ = knowledge.ApprovedKnowledge{}
