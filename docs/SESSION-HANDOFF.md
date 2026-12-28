# Session Handoff

**Date:** 2026-12-27
**Session:** 4 (Full Test-Suite Construction, Podman Full-Cycle E2E & Bug Discovery)

## Verified & Fixed in This Session
1. **Zero Untested Packages:** Added `contracts/contracts_test.go`, `cmd/maintainer/main_test.go`, `internal/control/cli_commands_test.go`, `internal/runtime/service_coverage_test.go`, `tests/e2e/podman_e2e_test.go`, `tests/e2e/acceptance_complete_test.go`, plus expanded `internal/{core,state,policy,knowledge,workspace,engines}` unit tests (`CodexAdapter`, `MaterializeDisposableGit`, `ApplyPatch`, `DiscoverSkills`, `Validate`, `CancelAll`).
2. **Real Bugs Caught & Fixed During Exhaustive Testing:**
   - `internal/control/server.go`: `DaemonServer.Shutdown` raced under concurrent HTTP `daemon stop` + caller `defer Shutdown()`; guarded with `sync.Once` and added `Done()` channel so foreground/background `cmdDaemon` exits cleanly on `daemon stop`.
   - `internal/control/client.go` & `cli.go`: Long `MAINTAINER_HOME` paths exceeded Linux `UNIX_PATH_MAX` (`108` bytes), breaking background daemon socket binds; added compact hashed fallback socket path with symlink (`<homeDir>/maintainer.sock`) plus `daemon.log` capture on background start.
   - `internal/runtime/service.go`: `PollGitHubOnce` skipped `persistDiscovery` before creating grants/tasks, triggering SQLite foreign-key failures on fresh repos.
   - `internal/engines/executable.go`, `internal/inventory/discover.go`, `internal/evidence/verifier.go`, `internal/workspace/sandbox.go`: Rootless `podman` now executes `ExecutableAdapter.Probe` inside the sandbox when containerized, discovers in-image binaries cleanly, and passes non-system host directories via `ExtraROPathsForCommand`.
3. **Full Rootless Podman E2E (`TestPodmanFullMaintenanceCycleV3AndContainerizedCLI`):** Verified compiled static `maintainer --version --json` inside rootless Podman plus full `Init -> Apply -> Solve -> B / B+T / B+P+T -> V3 Ready` workflow in rootless `--network=none` Podman containers.

## Remaining Non-Automatable / Operator Environment Steps
1. **Physical `linux/arm64` & Docker Runtime:** `bin/maintainer-linux-arm64` cross-compiles cleanly (`CGO_ENABLED=0`), while ARM64 execution and Docker daemon execution require external target hosts.
2. **Live Models, GitHub App & 25-Case Human Pilot:** `ollama serve` is reachable on `127.0.0.1:11434` with `"models":[]` (no weights pulled), live Codex API turns / external GitHub PRs require explicit operator credentials, and `docs/spec/05-pilot-worksheet.md` requires real consenting repositories.

## Session 5 · Adaptive routing specification patch

The documentation patch proposes R25–R29, B19–B24 and T25–T39. It adds an
operator-owned routing file with a Draft 2020-12 design schema, five routed YAML
fixtures and the existing single-model example as the compatibility case.
`make validate-spec` passed with five schemas, eleven examples and 23 negative
checks. `go vet ./...` and `go test -race ./...` passed on the existing working tree.
The routing acceptance cases remain unrun.

Begin implementation at B19 when authorized. First qualify model and destination
controls for one compatible local/hosted adapter and engine combination. Confirm
operator defaults for routing depth and cost with fixture data before publishing
default profiles. B20 and B21 are prerequisites for B22. See
[ADR 0005](adr/0005-runtime-owned-model-routing.md) and the
[routing backlog](spec/03-roadmap-and-backlog.md#adaptive-routing-delivery).

The pre-existing dirty tree includes the Ollama worker, live model tests and
changes to Codex, verifier and workspace behavior. It was outside the scope
of the routing documentation patch. Ollama's local inventory reported a pulled
model during inspection. A successful live V3 repair, Docker runtime and physical
ARM64 qualification still need recorded evidence. The external paired pilot
still needs consenting repositories and authorized provider access.

## Session 6 · Routing implementation and local verification

The running CLI and daemon load the optional registry and pin its effective digest
in plans and routed tasks. The compatible inference adapter sends bounded
structured requests with no redirects or worker-held provider credentials.
SQLite migration 3 records durable attempts, policy approval and atomic budget
charges. Escalation resumes from scoped checkpoints and uses the original
counterfactual verifier. Local fixture results cover restricted approval after
restart, V3 evidence and an outage with an authorized fallback and a filtered
cloud candidate. Direct CLI exposed the preloaded Ollama endpoint to a synthetic
probe only, which succeeded and reported 63 input and 15 output tokens. Using schema-constrained
file proposals, the live local issue produced V2 draft evidence, with the baseline
suite intact and no isolated regression witness. A synthetic second-tier repair
carried a scoped candidate into its next workspace and independently reached V3.
The Linux ARM64 static binary cross-build succeeded, while hardware execution
remains pending.

Model status, cost and verification cohorts, and an explicit within-profile
historical ranking mode are available. Runtime-enforced GPU metering, additional
qualified engine/provider mappings, review and CI routing event integration,
provider-verified receipt reconciliation, and fleet optimization remain open.
An operator can reconcile a stopped request to release its slot while preserving
unknown cost and token exposure.
The current native route processes bounded implementation prompts. Legacy Codex
and executable paths remain available with routing disabled.

Continue qualification with the founder-selected engine and hosted endpoint.
Run one hosted and one live disconnected V3 repair and record the complete
T25–T39 matrix. Preserve the other in-progress Ollama and sandbox changes.

Final checks on the implementation passed with `go vet ./...`,
`go test -race ./...`, `MAINTAINER_LIVE_OLLAMA=0 make test-e2e`,
`make validate-spec` and `git diff --check`. The separate live local probe and V2
draft experiment above supply the recorded model evidence.

## Session 7 · Live proxy qualification and connected review

The opt-in `TestLiveRoutedOllamaProxyRepair` reached V3 through a loopback
OpenAI-compatible proxy backed by preloaded Ollama. The primary provider returned
a controlled 503. The planned fallback used 245 input and 101 output tokens on
the recorded run. The original test suite was intact, with the added witness
failing on base and passing on the candidate. This was a guided change fixture.
The separate unassisted orders repair through the legacy executable adapter
failed verification when the regression still failed on the candidate. The
Codex/Ollama investigation call normalized usage successfully.

Connected publication now constructs a commit from the independently verified
tree and updates only the owned branch with an explicit expected head. A
temporary bare Git fixture confirmed the default branch and later reviewer
commits are preserved. Published tasks remain in review. Refreshing a tracked
PR records trusted review or allowlisted CI signals for its exact head.
A full fixture confirmed an approved CI failure selected the configured revision
model, reached V3 again and updated the existing PR branch under its prior head.
The operator starts that revision through `resume`. Optional daemon polling
refreshes review state without launching new model runs.

The hosted synthetic test is ready for an explicitly authorized model and
private token-file path. No hosted credentials were available during local
qualification. A production hosted repair, real GitHub App repository exercise,
hardware-level GPU quotas, physical ARM64 execution and the consenting external
pilot remain open. The generic compatible endpoint keeps failing closed on
unsupported hard GPU quotas.

## Session 8 · Docker Desktop 29.9.3, Unassisted Ollama V3 & Codex-in-Bwrap Hardening

1. **Real Docker Runtime (`29.9.3`):** `ResolveContainerBinary("docker")` bypasses dead `/home/shiva/.local/bin/docker` and `~/bin/docker` wrappers to select `/usr/bin/docker`. `Containerfile` built (`golang:1.27.2` -> `debian:bookworm-slim`) and passed hardened `--cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none` smoke verification (`--version --json`, `bundle export`/`verify`, `init`, `validate`, `plan`), and `TestContainerFullMaintenanceCycleV3AndCLI` passed for both `podman` (`13.35s`) and `docker` (`9.75s`). `HasSandboxCapabilities` also detects `/usr/bin/docker`.
2. **Codex + Ollama + Verifier Fixes:**
   - `ExtraROPathsForCommand` now follows symlink chains (`os.Readlink` + `filepath.EvalSymlinks`) so `/home/shiva/.local/bin/codex` -> `~/.codex/packages/standalone/current/bin/codex` runs inside `bwrap` without exposing `~/.codex/auth.json` or `sessions/`.
   - `CodexAdapter` (`BuildCodexExecArgv`, `Execute`, `NormalizeCodexJSONL`) passes `--skip-git-repo-check`, `--local-provider` / `-m`, and `-c approval_policy="never"`, resolves bare `codex` on host/bwrap `PATH`, and surfaces `item.completed` `error`/`warning` metadata items cleanly.
   - `internal/evidence/verifier.go` populates clear diagnostic `gaps` whenever `candidateWitness` or required `B+P+T` checks fail so `verification_blocked` never omits the failing test details.
3. **Live Local Model Qualification (`ollama 0.31.1` + `qwen2.5-coder:3b` on RTX 3050 GPU):**
   - Added generic Adapter v1 worker `examples/adapters/ollama-worker.py` (`writePaths`-restricted `/api/chat` client) and `tests/e2e/ollama_live_e2e_test.go`.
   - `TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle` now achieves reproducible `V3` / `ready` (`16.0–19.4s`, `911` input / `698` output tokens across three consecutive `-race` runs, plus passing the held-out B01 oracle).
   - `TestLiveRoutedOllamaProxyRepair` passes `V3` (`4.95s`, `250` in / `101` out), and `TestLiveCodexCLIWithOllamaInBwrap` passes inside `bwrap` (`2.71s` warm, `1054` in / `62` out, zero approval warnings; full autonomous Codex OSS file editing awaits a larger tool-calling model since `qwen2.5-coder:3b` lacks Codex metadata and emits JSON blocks in text).

## Session 9 · GitHub Poll Fix, Native GitHub App Auth, T25–T39 Matrix & Live Sandbox GitHub App E2E

1. **GitHub Poll Retry & Grant Authority Upgrade:** Added `state.Store.HasEvent` and atomic `state.Store.UpgradeTaskGrant`, and fixed `ProcessGitHubPoll` + `IngestGitHubIssueTask` so transient `GetIssue` failures are retried instead of dropped as seen events, while trusted `maintainer:fix` labels issue a new implementation grant and revoke the prior triage-only grant (`TestGitHubPollRetriesIssueFetchAndUpgradesInvestigationGrant` passing).
2. **Native GitHub App Token Authentication (`internal/sources/app_auth.go`):** Implemented pure-Go RS256 JWT signing + repo-scoped short-lived installation token minting/caching (`AppTokenProvider`, `NewAppTokenProviderFromFile`), wired dynamically via `tokenSource` into `HTTPGitHubClient`, `HTTPGitHubPRClient`, `gitBranchClient` (`x-access-token` HTTPS push), and `Service.resolveGitHubConfig` (`MAINTAINER_GITHUB_APP_ID`, `MAINTAINER_GITHUB_APP_KEY_FILE`, optional `MAINTAINER_GITHUB_APP_INSTALLATION_ID`, and `MAINTAINER_GITHUB_TOKEN_FILE`), verified with `TestResolveGitHubConfigUsesAppTokenProvider`.
3. **Full `T25`–`T39` Routing Acceptance Matrix:** Added `tests/e2e/acceptance_routing_t25_t39_test.go` covering all `T25`–`T39` requirements (`12/12` subtests green in `-race`).
4. **Live Sandbox GitHub App Exercise (`RavaniRoshan/maintai-sandbox-orders`):** Registered & installed scoped private GitHub App `maintai-sandbox-438275` (`App ID 6427963`, `Installation 198396311`) via Brave CDP manifest flow (keeping key outside repo at `~/.local/state/maintai-sandbox-test/app-key.pem`). `TestLiveGitHubAppSandboxPollSolveBranchPRAndOracle` creates a live sandbox issue, polls via App installation token, repairs `orders-py` with `qwen2.5-coder:3b` in `bwrap`, independently verifies `V3`, guarded-pushes the task branch, opens and refreshes the live PR, verifies the freshly cloned remote PR branch against the held-out B01 oracle, and cleans up the PR/branch/issue.
5. **Local Adapter Worker Hardening (`examples/adapters/ollama-worker.py`):** Added root-cause-first prompting, heading/fence file block extraction, baseline-test overwrite protection (routing partial regression outputs to a non-colliding sibling test file), and a bounded local test-feedback repair loop (3/3 consecutive `V3` + B01 oracle passes in ~9.3–10.5s).
6. **Remaining External Work:** Hosted API qualification (`MAINTAINER_TEST_HOSTED=1`), physical `linux/arm64` execution (`bin/maintainer-linux-arm64`), `7B+` Codex OSS tool-calling turn, and the 25-case human pilot (`docs/spec/05-pilot-worksheet.md`).

## Session 10 · Docker Desktop 29.9.3 Re-Verification, Redesigned README & Astro Starlight GitHub Pages

1. **Docker 29.9.3 Re-Verification:** With `Docker Desktop 29.9.3` active, `Containerfile` built cleanly (`29.0s`) and executed `--cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none --version --json`; full `./tests/e2e/...` suite passed (`133.76s`) including both `TestContainerFullMaintenanceCycleV3AndCLI/podman` (`10.38s`) and `/docker` (`5.68s`), `T01`–`T24`, `T25`–`T39`, live Ollama `V3`, and live GitHub App issue `#13` -> PR `#14`.
2. **README Redesign & SVG Assets (`assets/readme/`):** Redesigned `README.md` with project-native pure SVG assets (`hero.svg`, `workflow.svg`) audited via `audit_readme.py` and rendered across `900px` desktop / `360px` dark mobile viewports.
3. **Astro Starlight Documentation Site (`site/` + `.github/workflows/docs.yml`):** Built structured Diátaxis documentation under `site/` (Tutorials, How-To Guides, Architecture/Verification/Security Explanation, CLI/Schema/Matrix Reference) published via GitHub Actions Pages to `https://ravaniroshan.github.io/maintai/`.
