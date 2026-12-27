package control

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/inventory"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/state"
)

func routingOperation(group string, args []string) (string, error) {
	if group == "routing" && len(args) == 4 && args[0] == "reconcile" && args[3] == "--confirmed-stopped" {
		return "reconcile", nil
	}
	if len(args) == 1 && (group == "models" && (args[0] == "list" || args[0] == "status") || group == "routing" && args[0] == "validate") {
		return "registry", nil
	}
	if len(args) == 2 && group == "models" && (args[0] == "test" || args[0] == "benchmark") {
		return "test", nil
	}
	if len(args) == 2 && group == "routing" && args[0] == "performance" {
		return "performance", nil
	}
	if len(args) == 2 && group == "routing" && args[0] == "explain" {
		return "explain", nil
	}
	return "", core.InvalidInput("invalid_routing_command", "use models list|status|test MODEL|benchmark MODEL or routing validate|explain TASK|performance TASK|reconcile TASK RUN --confirmed-stopped")
}

func cmdRouting(ctx context.Context, svc *runtime.Service, group string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	op, err := routingOperation(group, args)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	switch op {
	case "reconcile":
		err := svc.ReconcileInference(ctx, args[1], args[2], "")
		return emitRoutingResult(stdout, stderr, jsonOut, map[string]string{"reconciledRun": args[2]}, err)
	case "registry":
		status, err := svc.ModelRegistry(ctx)
		return emitRoutingResult(stdout, stderr, jsonOut, status, err)
	case "test":
		probe, err := svc.TestModel(ctx, args[1], "")
		return emitRoutingResult(stdout, stderr, jsonOut, probe, err)
	case "performance":
		report, err := svc.RoutingPerformance(ctx, args[1])
		return emitRoutingResult(stdout, stderr, jsonOut, report, err)
	default:
		logs, err := svc.Logs(ctx, args[1])
		return emitRoutingResult(stdout, stderr, jsonOut, logs, err)
	}
}

func dispatchRouting(ctx context.Context, client *SocketClient, group string, args []string, stdout, stderr io.Writer, jsonOut bool) int {
	op, err := routingOperation(group, args)
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	switch op {
	case "reconcile":
		var response map[string]string
		_, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks/"+url.PathEscape(args[1])+"/actions", "",
			map[string]any{"action": "reconcileInference", "runId": args[2], "confirmedStopped": true}, &response)
		return emitRoutingResult(stdout, stderr, jsonOut, response, err)
	case "registry":
		var status runtime.ModelRegistryStatus
		_, err := client.DoJSON(ctx, http.MethodGet, "/v1/models", "", nil, &status)
		return emitRoutingResult(stdout, stderr, jsonOut, status, err)
	case "test":
		var probe runtime.ModelProbeResult
		_, err := client.DoJSON(ctx, http.MethodPost, "/v1/models/test", "", map[string]string{"model": args[1]}, &probe)
		return emitRoutingResult(stdout, stderr, jsonOut, probe, err)
	case "performance":
		var report []state.RoutingPerformance
		_, err := client.DoJSON(ctx, http.MethodGet, "/v1/tasks/"+url.PathEscape(args[1])+"/routing-performance", "", nil, &report)
		return emitRoutingResult(stdout, stderr, jsonOut, report, err)
	default:
		var logs runtime.LogsResult
		_, err := client.DoJSON(ctx, http.MethodGet, "/v1/tasks/"+url.PathEscape(args[1])+"/logs", "", nil, &logs)
		return emitRoutingResult(stdout, stderr, jsonOut, logs, err)
	}
}

func emitRoutingResult(stdout, stderr io.Writer, jsonOut bool, value any, err error) int {
	if err != nil {
		return emitError(stdout, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(stdout, value)
	}
	switch v := value.(type) {
	case map[string]string:
		fmt.Fprintf(stdout, "Reconciled inference run %s\n", v["reconciledRun"])
	case runtime.ModelRegistryStatus:
		if v.Digest == "" {
			fmt.Fprintln(stdout, "Single-engine mode")
		}
		for _, m := range v.Models {
			fmt.Fprintf(stdout, "%s  %s  %s  %s  health=%s\n", m.Name, m.Provider, m.Destination, m.State, m.Health)
		}
	case runtime.ModelProbeResult:
		fmt.Fprintf(stdout, "%s  %s  %d ms\n", v.Model, v.State, v.DurationMilliseconds)
	case []state.RoutingPerformance:
		for _, report := range v {
			fmt.Fprintf(stdout, "%s/%s  %d verified / %d tasks  %d attempts", report.Profile, report.EntryModel, report.Verified, report.Tasks, report.Attempts)
			if report.CostPerVerifiedTaskMicrosUSD != nil {
				fmt.Fprintf(stdout, "  %d micro-USD per verified task", *report.CostPerVerifiedTaskMicrosUSD)
			}
			fmt.Fprintln(stdout)
		}
	case runtime.LogsResult:
		for _, d := range v.Decisions {
			fmt.Fprintf(stdout, "%s  %s\n", d.EventType, d.PayloadJSON)
		}
		for _, a := range v.Routing {
			fmt.Fprintf(stdout, "%s  %s/%s  %s  %s\n", a.RunID, a.Provider, a.Model, a.Reason, a.Outcome)
		}
	}
	return core.ExitOK
}

func (s *DaemonServer) handleModels(w http.ResponseWriter, r *http.Request) {
	status, err := s.svc.ModelRegistry(r.Context())
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, status)
}

func (s *DaemonServer) handleModelTest(_ http.ResponseWriter, r *http.Request, body []byte) (int, any, error) {
	var request struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		return 0, nil, core.InvalidInput("invalid_json", err.Error())
	}
	if request.Model == "" {
		return 0, nil, core.InvalidInput("missing_model", "a model name is required")
	}
	probe, err := s.svc.TestModel(r.Context(), request.Model, actorFromRequest(r))
	return http.StatusOK, probe, err
}

func printRoutingPreview(out io.Writer, routes []inventory.RoutingPreview) {
	for _, r := range routes {
		rate := "pricing unavailable"
		if r.Pricing != nil {
			rate = fmt.Sprintf("input %d, output %d micro-USD per million tokens", r.Pricing.Input, r.Pricing.Output)
		}
		fmt.Fprintf(out, "  Profile %s · %s/%s · destination %s · approval %t · %s\n", r.Profile, r.Provider, r.Model, r.Destination, r.Approval, rate)
	}
}

func (s *DaemonServer) handleRoutingPerformance(w http.ResponseWriter, r *http.Request) {
	report, err := s.svc.RoutingPerformance(r.Context(), r.PathValue("id"))
	if err != nil {
		writeAPIError(w, r.Header.Get("X-Request-Id"), err)
		return
	}
	writeAPIJSON(w, http.StatusOK, report)
}
