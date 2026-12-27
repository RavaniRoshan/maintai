package delivery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviewSignalsUseCurrentHeadAndApprovedIdentities(t *testing.T) {
	head := strings.Repeat("a", 40)
	old := strings.Repeat("b", 40)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/pulls/7/reviews":
			fmt.Fprintf(w, `[
			  {"id":1,"commit_id":%q,"state":"CHANGES_REQUESTED","user":{"login":"allowed"}},
			  {"id":2,"commit_id":%q,"state":"CHANGES_REQUESTED","user":{"login":"outsider"}},
			  {"id":3,"commit_id":%q,"state":"CHANGES_REQUESTED","user":{"login":"allowed"},"body":"Check the boundary"}
			]`, old, head, head)
		case "/repos/org/repo/pulls/7/reviews/3/comments":
			fmt.Fprint(w, `[{"path":"src/calc.go"}]`)
		case "/repos/org/repo/commits/" + head + "/check-runs":
			fmt.Fprintf(w, `{"total_count":4,"check_runs":[
			  {"id":6,"head_sha":%q,"name":"unit","status":"completed","conclusion":"failure","app":{"id":1}},
			  {"id":7,"head_sha":%q,"name":"unit","status":"completed","conclusion":"failure","app":{"id":2}},
			  {"id":8,"head_sha":%q,"name":"unit","status":"completed","conclusion":"failure","app":{"id":2}},
			  {"id":9,"head_sha":%q,"name":"unit","status":"in_progress","conclusion":"failure","app":{"id":2}}
			]}`, head, old, head, head)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewHTTPGitHubPRClient(server.URL, "", server.Client())
	signals, err := client.ReviewSignals(context.Background(), "org/repo", 7, head, []string{"gh:allowed"}, []TrustedCheck{{Name: "unit", AppID: 2}})
	if err != nil || len(signals) != 2 || signals[0].ID != "review:3" || len(signals[0].Paths) != 1 || signals[0].Paths[0] != "src/calc.go" || signals[1].ID != "check:8" {
		t.Fatalf("unexpected review signals %+v err=%v", signals, err)
	}
}
