package control

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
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

	svc, err := runtime.NewService(ctx, "", nil)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	defer svc.Close()

	wd, err := os.Getwd()
	if err != nil {
		return emitError(stdout, stderr, jsonOut, core.WrapBlocked("getwd_failed", "cannot resolve working directory", err))
	}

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
	default:
		return emitError(stdout, stderr, jsonOut, core.InvalidInput("unknown_command", fmt.Sprintf("unknown subcommand %q", sub)))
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

	flagArgs, posArgs := splitFlagsAndPositionals(args, map[string]bool{
		"--repo": true, "--agent": true, "--file": true, "--local": true, "--out": true,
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
		OutputDir:  *outDir,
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
  status     Show registration, task history, and evidence summary
  logs       Show redacted audit logs for a task`)
}
