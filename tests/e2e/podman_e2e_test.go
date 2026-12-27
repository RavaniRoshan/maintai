//go:build integration

package e2e

import (
	"archive/tar"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/runtime"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

func TestContainerFullMaintenanceCycleV3AndCLI(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)
	tmp := t.TempDir()

	// Compile static maintainer binary, Adapter v1 worker, and counterfactual check binary once for both runtimes.
	maintBin := filepath.Join(tmp, "maintainer")
	buildMaint := exec.CommandContext(ctx, "go", "build", "-o", maintBin, "./cmd/maintainer")
	buildMaint.Dir = root
	buildMaint.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildMaint.CombinedOutput(); err != nil {
		t.Fatalf("compile static maintainer: %v\n%s", err, out)
	}

	workerSrc := filepath.Join(tmp, "worker.go")
	workerBin := filepath.Join(tmp, "worker")
	workerCode := `package main
import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)
func emit(tid, rid string, seq int, typ string, data any) {
	b, _ := json.Marshal(data)
	out, _ := json.Marshal(map[string]any{
		"version": 1, "taskId": tid, "runId": rid, "sequence": seq, "type": typ, "data": json.RawMessage(b),
	})
	fmt.Println(string(out))
}
func main() {
	for _, a := range os.Args[1:] {
		if a == "--probe" {
			fmt.Println(` + "`" + `{"protocolVersion":1,"engine":"container-worker","supportedModes":["implement"],"supportsCancellation":true,"supportsMetering":true}` + "`" + `)
			return
		}
	}
	raw, _ := io.ReadAll(os.Stdin)
	var req map[string]any
	_ = json.Unmarshal(raw, &req)
	tid, _ := req["taskId"].(string)
	rid, _ := req["runId"].(string)
	emit(tid, rid, 1, "progress", map[string]any{"message": "patching src/orders/calc.txt inside container"})
	data, _ := os.ReadFile("/work/src/orders/calc.txt")
	_ = os.WriteFile("/work/src/orders/calc.txt", []byte(strings.ReplaceAll(string(data), "BUG", "FIXED")), 0o644)
	_ = os.WriteFile("/work/tests/orders/test_regression.txt", []byte("REGRESSION_WITNESS\n"), 0o644)
	emit(tid, rid, 2, "usage", map[string]any{"inputTokens": 200, "outputTokens": 50, "costMicrosUSD": 100})
	emit(tid, rid, 3, "result", map[string]any{"outcome": "proposed", "summary": "Fixed calc inside isolated container"})
}
`
	if err := os.WriteFile(workerSrc, []byte(workerCode), 0o644); err != nil {
		t.Fatalf("write worker.go: %v", err)
	}
	c1 := exec.CommandContext(ctx, "go", "build", "-o", workerBin, workerSrc)
	c1.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := c1.CombinedOutput(); err != nil {
		t.Fatalf("compile worker: %v\n%s", err, out)
	}

	checkSrc := filepath.Join(tmp, "check.go")
	checkBin := filepath.Join(tmp, "check")
	checkCode := `package main
import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)
func ev(action, test string) {
	b, _ := json.Marshal(map[string]any{"Action": action, "Package": "calc", "Test": test})
	fmt.Println(string(b))
}
func main() {
	srcBytes, _ := os.ReadFile("/work/src/orders/calc.txt")
	baseBytes, _ := os.ReadFile("/work/tests/orders/test_base.txt")
	_, hasWitness := os.Stat("/work/tests/orders/test_regression.txt")
	targeted := false
	for _, a := range os.Args[1:] {
		if a == "-run" {
			targeted = true
		}
	}
	allOK := true
	if !targeted && len(baseBytes) > 0 {
		ev("run", "TestBaseCalc")
		ev("pass", "TestBaseCalc")
	}
	if hasWitness == nil {
		ev("run", "TestWitnessBoundary")
		if strings.Contains(string(srcBytes), "FIXED") {
			ev("pass", "TestWitnessBoundary")
		} else {
			ev("output", "expected FIXED boundary")
			ev("fail", "TestWitnessBoundary")
			allOK = false
		}
	}
	if allOK {
		ev("pass", "")
		return
	}
	ev("fail", "")
	os.Exit(1)
}
`
	if err := os.WriteFile(checkSrc, []byte(checkCode), 0o644); err != nil {
		t.Fatalf("write check.go: %v", err)
	}
	c2 := exec.CommandContext(ctx, "go", "build", "-o", checkBin, checkSrc)
	c2.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := c2.CombinedOutput(); err != nil {
		t.Fatalf("compile check: %v\n%s", err, out)
	}

	tarPath := filepath.Join(tmp, "maintai-container-e2e.tar")
	tf, err := os.Create(tarPath)
	if err != nil {
		t.Fatalf("create tar: %v", err)
	}
	tw := tar.NewWriter(tf)
	addBin := func(hostPath, arcName string) {
		b, readErr := os.ReadFile(hostPath)
		if readErr != nil {
			t.Fatalf("read %s: %v", hostPath, readErr)
		}
		_ = tw.WriteHeader(&tar.Header{Name: arcName, Mode: 0o755, Size: int64(len(b))})
		_, _ = tw.Write(b)
	}
	addBin(maintBin, "usr/local/bin/maintainer")
	addBin(workerBin, "bin/worker")
	addBin(checkBin, "bin/check")
	for _, d := range []string{"work", "tmp", "sandbox-home"} {
		_ = tw.WriteHeader(&tar.Header{Name: d, Typeflag: tar.TypeDir, Mode: 0o755})
	}
	_ = tw.Close()
	_ = tf.Close()

	for _, backend := range []string{"podman", "docker"} {
		backend := backend
		t.Run(backend, func(t *testing.T) {
			rtBin, err := workspace.ResolveContainerBinary(backend)
			if err != nil {
				t.Skipf("%s unavailable: %v", backend, err)
			}
			// Verify daemon is actually responsive before running image import.
			if out, err := exec.CommandContext(ctx, rtBin, "info").CombinedOutput(); err != nil {
				t.Skipf("%s daemon unresponsive: %v (%s)", backend, err, strings.TrimSpace(string(out)))
			}

			imageTag := fmt.Sprintf("localhost/maintai-%s-e2e:%d", backend, time.Now().UnixNano())
			if out, err := exec.CommandContext(ctx, rtBin, "import", tarPath, imageTag).CombinedOutput(); err != nil {
				t.Fatalf("%s import failed: %v\n%s", backend, err, out)
			}
			defer func() {
				_ = exec.Command(rtBin, "rmi", "-f", imageTag).Run()
			}()

			// Verify compiled `maintainer` executes inside hardened container (`--read-only --network=none --cap-drop=ALL`).
			out, err := exec.CommandContext(ctx, rtBin, "run", "--rm", "--cap-drop=ALL", "--security-opt=no-new-privileges",
				"--read-only", "--network=none", imageTag, "/usr/local/bin/maintainer", "--version", "--json").CombinedOutput()
			if err != nil || !strings.Contains(string(out), `"goVersion"`) {
				t.Fatalf("containerized %s maintainer --version failed: %v\n%s", backend, err, out)
			}

			// Full Maintainer Init -> Apply -> Solve -> B/B+T/B+P+T Counterfactual V3 Workflow inside backend.
			subTmp := t.TempDir()
			repoDir := filepath.Join(subTmp, "repo")
			_ = os.MkdirAll(filepath.Join(repoDir, "src", "orders"), 0o755)
			_ = os.MkdirAll(filepath.Join(repoDir, "tests", "orders"), 0o755)
			_ = os.WriteFile(filepath.Join(repoDir, "src", "orders", "calc.txt"), []byte("BUG\n"), 0o644)
			_ = os.WriteFile(filepath.Join(repoDir, "tests", "orders", "test_base.txt"), []byte("BASE_OK\n"), 0o644)
			_ = os.MkdirAll(filepath.Join(repoDir, ".maintainer"), 0o755)
			manifest := `apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: container-calc
spec:
  mode: oneshot
  source: local
  agents:
    - name: container-calc
      engine: container-worker
      instructions: Fix calc inside container.
      writePaths: [src/orders, tests/orders]
      triggers: [manual]
      authorization: trusted
      checks: [calc-check]
      limits:
        taskSeconds: 600
        maxAttempts: 2
        maxRevisions: 3
        maxParallel: 1
  verification:
    readyMinimum: V3
    allowDraft: true
  memory:
    observations: scoped
    skills: approved
`
			_ = os.WriteFile(filepath.Join(repoDir, ".maintainer", "maintainer.yaml"), []byte(manifest), 0o644)
			for _, args := range [][]string{{"init", "-b", "main"}, {"add", "."}, {"commit", "-m", "base"}} {
				cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
				cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
				if gOut, gErr := cmd.CombinedOutput(); gErr != nil {
					t.Fatalf("git %v: %v\n%s", args, gErr, gOut)
				}
			}

			homeDir := filepath.Join(subTmp, "maint-home")
			_ = os.MkdirAll(homeDir, 0o700)
			instYAML := `version: 1
engines:
  container-worker:
    adapterType: executable
    command: ["/bin/worker"]
    sandbox: ` + backend + `
    image: "` + imageTag + `"
    networkPolicy: deny
    modelDestination: local-only
checks:
  calc-check:
    argv: ["/bin/check"]
    workdir: "."
    timeout: 60
    kind: gotest
allowedWritePaths:
  - src/orders
  - tests/orders
trustedActors:
  - "local:shiva"
`
			_ = os.WriteFile(filepath.Join(homeDir, "installation.yaml"), []byte(instYAML), 0o600)

			svc, err := runtime.NewService(ctx, homeDir, nil)
			if err != nil {
				t.Fatalf("NewService: %v", err)
			}
			defer svc.Close()

			if _, err := svc.Apply(ctx, repoDir, ""); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			res, err := svc.Solve(ctx, runtime.SolveInput{
				RepoRoot:  repoDir,
				Actor:     "local:shiva",
				LocalText: "Fix calc BUG with regression witness",
			})
			if err != nil {
				t.Fatalf("Solve inside %s failed: %v", backend, err)
			}
			if res.Evidence.Grade != core.GradeV3 || res.Evidence.Disposition != core.DispositionReady || !strings.Contains(res.Evidence.EnvironmentRef, backend) {
				t.Fatalf("expected V3 ready via %s, got %+v", backend, res.Evidence)
			}
			evBytes, _ := os.ReadFile(res.Bundle.EvidencePath)
			var decoded core.VerificationEvidence
			if err := json.Unmarshal(evBytes, &decoded); err != nil || decoded.BaseWitness != core.BaseExpectedFailure || decoded.CandidateWitness != core.CandidatePass {
				t.Fatalf("unexpected exported %s evidence JSON: %s (%v)", backend, evBytes, err)
			}
		})
	}
}
