# Maintainer Agents — Operating Guide

## Supported Host Matrix (Verified in Local Environment)

| Component | Tested Version / Target | Status | Notes |
| --- | --- | --- | --- |
| OS / Arch | Linux `x86_64` (`linux/amd64`) / `linux/arm64` build | **Tested (`amd64`), Cross-Built (`arm64`)** | `bwrap 0.9.0` & rootless `podman 4.9.3` `--network=none` verified on `amd64`. Static `linux/arm64` builds cleanly (`make build-arm64`), untested on ARM64 hardware. |
| Go Toolchain | Go `1.27.2` (pure-Go SQLite via `modernc.org/sqlite`) | **Tested** | Builds static/CGo-free `./bin/maintainer` & `./bin/maintainer-linux-arm64` and runs `go test -json` verification. |
| Python Runner | Python `3.12.3` + `pytest 9.0.3` (`--junitxml`) | **Tested** | Counterfactual `B` / `B+T` / `B+P+T` witness + tamper/setup detection verified. |
| Node Runner | Node `v24.21.0` (`node --test --test-reporter=tap`) | **Tested** | Counterfactual `B` / `B+T` / `B+P+T` witness verified on `calc-node`. |
| OCI Containers | `podman 4.9.3` (rootless), `Docker Desktop 29.9.3` | **Both Tested (V3 E2E + Containerfile)** | Both rootless Podman and Docker (`--cap-drop=ALL --read-only --network=none`) verified offline across `Containerfile` CLI commands and `TestContainerFullMaintenanceCycleV3AndCLI`. |
| Codex CLI | `codex-cli 0.180.0` | **Bwrap + Ollama `--oss` Turn Tested; Cloud API Unrun** | Flags (`-c approval_policy="never"`, `--local-provider`), host symlink mounts in `bwrap`, and JSONL normalization verified against live `qwen2.5-coder:3b`; remote paid API turns withheld. |
| Local Ollama | `ollama 0.31.1` (`qwen2.5-coder:3b`) | **Tested (Unassisted & Routed V3)** | Verified end-to-end unassisted `orders-py` V3 + held-out B01 oracle via `examples/adapters/ollama-worker.py` and routed loopback fallback proxy (`TestLiveRoutedOllamaProxyRepair`). |
| GitHub API | REST v3 (`HTTPGitHubClient`, `AppTokenProvider`, `PublishGuardedPR`) | **Verified Live on Sandbox App + HTTP Mocks** | Native RS256 App JWT -> repo-scoped installation token (`internal/sources/app_auth.go`), live polling, guarded `--force-with-lease` branch push, PR creation, and review refresh verified against private `RavaniRoshan/maintai-sandbox-orders`. |

---

## Quick Start (Local Disconnected Mode)

1. **Build binary:**
   ```sh
   make build
   ```
2. **Create operator-owned `installation.yaml` outside the repo checkout (`~/.local/state/maintainer/installation.yaml` or `$MAINTAINER_HOME/installation.yaml`):**
   ```yaml
   version: 1
   engines:
     local-worker:
       adapterType: executable
       command: ["python3", "/abs/path/to/worker"]
       sandbox: bwrap
       networkPolicy: deny
       modelDestination: local-only
   checks:
     unit-tests:
       argv: ["pytest"]
       workdir: "."
       timeout: 120
       kind: pytest
   allowedWritePaths:
     - src/orders
     - tests/orders
   protectedPaths:
     - .git
     - .github/workflows
     - .maintainer
   maxLimits:
     taskSeconds: 900
     maxAttempts: 3
     maxRevisions: 5
     maxParallel: 1
   trustedActors:
     - "local:your-user"
   ```
3. **Initialize & inspect (read-only):**
   ```sh
   ./bin/maintainer init --repo /path/to/repo
   ./bin/maintainer validate --repo /path/to/repo
   ./bin/maintainer plan --repo /path/to/repo
   ./bin/maintainer apply --repo /path/to/repo
   ```
4. **Assign a bounded repair:**
   ```sh
   ./bin/maintainer solve --repo /path/to/repo --file issue.md
   ./bin/maintainer status --repo /path/to/repo
   ./bin/maintainer logs <task-id>
   ```

---

## CLI Command Reference

- `maintainer [--json] init [--repo PATH] [--export PATH] [--force]`
- `maintainer [--json] validate [--repo PATH] [--file PATH]`
- `maintainer [--json] plan [--repo PATH]`
- `maintainer [--json] apply [--repo PATH] [--plan ID]`
- `maintainer [--json] solve [--repo PATH] [--agent NAME] [--file PATH | --local TEXT] [--out DIR] [--async]`
- `maintainer [--json] daemon start [--foreground=true|false] | stop | health`
- `maintainer [--json] pause --all [--reason TEXT]`
- `maintainer [--json] cancel --all`
- `maintainer [--json] resume [--all | <task-id>] [--repo PATH] [--engine NAME]`
- `maintainer [--json] status [--repo PATH]`
- `maintainer [--json] logs <task-id>`
- `maintainer [--json] memory list|export|approve-skill [...]`
- `maintainer [--json] backup create --out DIR | restore --from DIR --home NEW_HOME`
- `maintainer [--json] bundle export --out DIR | verify --from DIR`

Exit codes: `0` success, `2` invalid input/config, `3` missing capability, `4` authorization denied, `5` resource limit, `6` blocked/verification failure, `7` external state uncertain.

---

## Backup, Restore & Offline Kit

### Consistent Backup & Paused Restore
```sh
./bin/maintainer backup create --out /var/backups/maintainer-2026-12-27
./bin/maintainer backup restore --from /var/backups/maintainer-2026-12-27 --home /var/lib/maintainer-restored
```
Restores run `PRAGMA integrity_check`, verify SHA-256 checksums for SQLite and private artifacts, clear abandoned leases/path locks, mark in-flight executions `lost`, and force `pausedAll = true` until an operator verifies external state and runs `maintainer resume --all`.

### Offline Bundle Export & Verification
```sh
./bin/maintainer bundle export --out /opt/maintainer-kit
./bin/maintainer bundle verify --from /opt/maintainer-kit
```
Verifies embedded Draft 2020-12 contract schemas, offline templates, license inventory, and `SHA256SUMS` completely offline.

## Adaptive Model Routing and Escalation

Keep the existing engine binding for single-model operation. To opt in, put
`model-routing.yaml` beside the selected operator-owned `installation.yaml`.
Start from the [configuration examples](spec/06-examples.md#model-routing-examples)
and use your endpoint, model ID, data classes and budget. The routed patch adapter
uses an OpenAI-compatible chat endpoint with structured JSON output. Add the
`json-schema` capability for a qualified endpoint that supports schema-constrained responses. The agent's
configured engine binding still constrains egress and supplies the verifier sandbox.
A cloud route requires `networkPolicy: allow-broker`, an engine destination policy
that permits cloud inference and explicit provider permission in the registry.
The existing legacy adapters continue to work when routing is absent.

Store each `secret:NAME` as a private regular file at
`$MAINTAINER_HOME/secrets/NAME`. Numeric loopback HTTP is supported for local
inference. Remote private and cloud endpoints require HTTPS and must resolve to
their declared network class. To allow committed approved knowledge or scoped
observations, include `approved-knowledge` or `internal` respectively in the
provider's data classes in addition to `repository`.

```sh
maintainer routing validate
maintainer models list
maintainer models test LOCAL_MODEL
maintainer plan
maintainer apply --plan PLAN_ID
maintainer solve --file issue.md --model LOCAL_MODEL
maintainer routing explain TASK_ID
```

Omit the pin to allow configured escalation. Use `--no-escalation` for a bounded
assignment with no automatic switches. If a route waits for approval, approve
the exact pending model and attempt with
`maintainer resume TASK_ID --model MODEL --approve-model`. After a deliberate
routing policy or budget change, review and apply its plan, then authorize its
digest with `maintainer resume TASK_ID --routing-policy DIGEST`. Prior attempts
and charges still count. An uncertain dispatch retains its reservation. After confirming the provider
request has stopped, run `maintainer routing reconcile TASK_ID RUN_ID --confirmed-stopped`.
This releases its held concurrency slot. Unknown cost and token usage keep their
reserved bounds.

`models status` reports cached observations and never sends inference.
`models benchmark MODEL` runs the same single synthetic sample as `models test`
and reports elapsed time and usage. `routing performance TASK_ID` reports
repository-scoped cohorts by initial profile, model and policy digest. Reported
cost per verified task includes failed attempts and is omitted when accounting
is incomplete. Set `routing.historicalRanking` with named profiles and an explicit
minimum sample count to opt into ranking. It considers same-policy and same-class
routes with at least the initial choice's observed verification rate.

See [implementation and qualification status](PROJECT-STATUS.md#adaptive-model-routing-and-escalation)
for outstanding engine, provider, hardware and release coverage.

## Pull request review and CI

A GitHub publication commits the independently verified tree into the task's
owned branch. It checks the remote default branch against the verified base and
pushes under an exact expected-head condition. A successful publication keeps
the task in review. The publisher requires the repository's configured GitHub
credentials with Git contents and pull request permissions.

Use `maintainer review TASK_ID` to refresh the pull request. The runtime checks
the repository, branch, and pinned commit before accepting review signals. Add
trusted reviewers as `gh:LOGIN` entries in `trustedActors`. Set `reviewChecks`
in the operator's `installation.yaml` to accept CI failure signals by exact check
name and GitHub App ID.

```yaml
reviewChecks:
  - name: approved-ci
    appId: 123
pollReviews: true
```

Use `maintainer resume TASK_ID` when review reports an eligible revision. The
original grant, remaining limits and independent verifier still apply. A routing
tier can match `review-rejection` or `ci-failure`. A changed remote head or base
invalidates the prior evidence and pauses the revision. `pollReviews` enables
read-only refresh during daemon ticks. It defaults to false.

## Verify an inference endpoint

`go test -tags=integration ./tests/e2e -run '^TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle$' -count=1 -v`
runs an unassisted Adapter v1 local Ollama repair (`examples/adapters/ollama-worker.py`
backed by `qwen2.5-coder:3b` inside `bwrap` with `networkPolicy: allow-broker`)
through independent V3 counterfactual verification (`--unshare-net`) and the
held-out B01 external oracle, while `TestLiveCodexCLIWithOllamaInBwrap` verifies
`codex-cli --oss --local-provider ollama` inside `bwrap` (set
`MAINTAINER_LIVE_OLLAMA=0` to skip when Ollama is present).

`MAINTAINER_LIVE_ROUTING=1 go test -tags=integration ./tests/e2e -run '^TestLiveRoutedOllamaProxyRepair$' -count=1 -v`
runs the metered fallback and independent verifier through a loopback proxy.
It uses a guided fixture and an installed Ollama model. Set
`MAINTAINER_TEST_OLLAMA_MODEL` to choose another preloaded model.

`MAINTAINER_LIVE_GITHUB=1 MAINTAINER_LIVE_GITHUB_REPO=OWNER/REPO MAINTAINER_GITHUB_APP_ID=... MAINTAINER_GITHUB_APP_KEY_FILE=... go test -tags=integration ./tests/e2e -run '^TestLiveGitHubAppSandboxPollSolveBranchPRAndOracle$' -count=1 -v`
exercises real GitHub App authentication (`MAINTAINER_GITHUB_APP_ID`,
`MAINTAINER_GITHUB_APP_KEY_FILE`, optional
`MAINTAINER_GITHUB_APP_INSTALLATION_ID` or `MAINTAINER_GITHUB_TOKEN_FILE` /
`GITHUB_TOKEN`), polls a newly labeled issue, solves via live Ollama in
`bwrap`, pushes the verified tree over HTTPS `--force-with-lease`, opens and
refreshes a guarded PR, verifies the remote PR branch against the B01 oracle,
and cleans up the test PR/branch/issue.

For an approved hosted endpoint, set `MAINTAINER_TEST_HOSTED=1`,
`MAINTAINER_TEST_HOSTED_MODEL` and `MAINTAINER_TEST_HOSTED_SECRET_FILE` to the
model ID and path to the private token file. Set
`MAINTAINER_TEST_HOSTED_ENDPOINT` if using an endpoint other than NVIDIA NIM.
Then run
`go test -tags=integration ./tests/e2e -run '^TestLiveHostedSyntheticProbe$' -count=1 -v`.
This sends one token-bounded synthetic inference request and records metering.
The [NVIDIA NIM API reference](https://docs.api.nvidia.com/nim/reference/llm-apis)
lists endpoint and model details.

Hard GPU utilization and GPU-time quotas require an inference backend whose
resource use can be controlled. The generic HTTP adapter enforces configured
concurrent inference slots and rejects unsupported hard GPU quotas.
