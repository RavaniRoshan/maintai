package control

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
)

func cmdReview(ctx context.Context, svc *runtime.Service, args []string, out, stderr io.Writer, jsonOut bool) int {
	if len(args) != 1 {
		return emitError(out, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer review TASK"))
	}
	result, err := svc.RefreshReview(ctx, args[0])
	return emitReviewResult(out, stderr, jsonOut, result, err)
}

func dispatchReview(ctx context.Context, client *SocketClient, args []string, out, stderr io.Writer, jsonOut bool) int {
	if len(args) != 1 {
		return emitError(out, stderr, jsonOut, core.InvalidInput("missing_task_id", "usage: maintainer review TASK"))
	}
	var result runtime.ReviewResult
	_, err := client.DoJSON(ctx, http.MethodPost, "/v1/tasks/"+url.PathEscape(args[0])+"/actions", "", map[string]string{"action": "refreshReview"}, &result)
	return emitReviewResult(out, stderr, jsonOut, result, err)
}

func emitReviewResult(out, stderr io.Writer, jsonOut bool, result runtime.ReviewResult, err error) int {
	if err != nil {
		return emitError(out, stderr, jsonOut, err)
	}
	if jsonOut {
		return emitJSON(out, result)
	}
	fmt.Fprintf(out, "Task %s · %s\n", result.Task.TaskID, result.Task.State)
	if result.PendingSignal != "" {
		fmt.Fprintf(out, "Pending revision %s (%s)\n", result.PendingSignal, result.PendingReason)
	}
	return core.ExitOK
}
