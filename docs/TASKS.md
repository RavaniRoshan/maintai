# Tasks

Tracked against `docs/spec/03-roadmap-and-backlog.md` and `docs/spec/04-acceptance-and-release.md`:

- [x] Initialize git repository, Go module (`go.mod`), `Makefile`, `.gitignore`, `AGENTS.md`, ADRs, and project memory layout.
- [x] **B01–B10:** Fixtures, host probes, contracts, SQLite state, read-only discovery, `bwrap` workspace isolation, local intake, Adapter v1 + Codex wrapper, counterfactual `pytest` verifier, outbox-first local bundle & guarded PR boundary.
- [x] **B15 · Context:** `internal/state` v2 migrations, scoped observations (`T20`), `.maintainer/knowledge/` portable exports (`T21`, `T23`), `.maintainer/skills/` SHA-256 trust (`T22`).
- [x] **B14 · Coordination:** Path-prefix locks, atomic budget reservations & unknown-cost ceiling halt, base-drift evidence invalidation, restart recovery (`T16`, `T17`, `T18`).
- [x] **B16 · Portability:** Go (`go test -json`) + Node (`node --test` TAP) verification profiles and cross-engine `ResumeTask` checkpoint replay (`T19`).
- [x] **B12–B13 · Intake & Review:** GitHub polling with watermarks, untrusted triage, trusted label grants/revocations, `auto-confirmed` rules, UTC cron catch-up, and PR revision/scope-expansion/closure lifecycle (`T05`–`T08`, `T12`).
- [x] **B11 · Service:** Owner-only Unix domain socket daemon (`SO_PEERCRED`, `flock`), §25 HTTP/JSON API + idempotency keys, async `202` runs, `daemon`, `pause`, `cancel`, `resume`, `memory`, `backup`, `bundle` CLI (`T13`).
- [x] **B17 · Offline Kit:** `bundle export|verify` (`SHA256SUMS`) and `CheckModelEndpoint` loopback enforcement & endpoint-loss pause without external fallback (`T14`).
- [x] **B18 · Acceptance & Docs:** Consistent `VACUUM INTO` backup & paused restore (`T23`), `T01–T24` automated acceptance suite (`tests/e2e/acceptance_t01_t24_test.go`), `docs/OPERATING-GUIDE.md`, ADRs `0003` & `0004`.
- [x] **Runtime Wiring, Podman & §34 Release Blockers:** Wired `VerifySkillTrust` / `.maintainer/knowledge/` / scoped observations into `executeTaskPipeline` (`ReleaseReservation` on pre-flight abort); wired `Apply` `scheduleUTC` registration, `DaemonServer` background tick loop, `Solve <issueNum>`, and `HTTPGitHubPRClient`; fixed rootless `podman` (`--userns=keep-id`, `/sandbox-home` bind mount) with `TestPodmanRootlessSandboxOffline`; added candidate diff case-collision guard, `401`/`403` token denial (`ExitAuthDenied`), `tests/e2e/release_blockers_test.go`, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `Containerfile`, `.github/workflows/ci.yml`, `make build-arm64`, and `--version`.

- [x] **Container, Live Local Model & GitHub App Sandbox Qualification:** Built `Containerfile` in `Docker Desktop 29.9.3`, passed hardened `--cap-drop=ALL --read-only --network=none` containerized CLI + `TestContainerFullMaintenanceCycleV3AndCLI/{podman,docker}`, pulled `qwen2.5-coder:3b` in `ollama 0.31.1`, fixed `ExtraROPathsForCommand` symlink chains + `CodexAdapter` `approval_policy="never"` / JSONL warnings + blocked witness `Gaps` diagnostics + `ProcessGitHubPoll` retry/grant-upgrade, added native RS256 GitHub App token provider (`internal/sources/app_auth.go`), and verified `TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle`, `TestLiveCodexCLIWithOllamaInBwrap`, and live `TestLiveGitHubAppSandboxPollSolveBranchPRAndOracle` (`maintai-sandbox-438275` -> PR #4 -> V3 + held-out B01 oracle).

## Remaining External / Hardware Qualification (Outside Local Automated Fixtures)
- [ ] Run paired 25-case real-world pilot (`docs/spec/05-pilot-worksheet.md`) against consenting external repositories and authorized live models.
- [ ] Execute `bin/maintainer-linux-arm64` and loaded container images (`Containerfile`) on physical `linux/arm64` hardware, and qualify an authorized hosted/tool-calling Codex model (`7B+` OSS or API) beyond `qwen2.5-coder:3b`.

## Adaptive Model Routing and Escalation

- [x] Specify R25–R29 and validate the routing schema and all six example scenarios.
- [x] **B19 implementation:** Load the optional registry, enforce compatible-provider endpoints, and run an explicit preloaded Ollama probe.
- [x] **B20 implementation:** Digest routing plans, preview profiles and transfer classes, and enforce pins, scope and destination at dispatch.
- [x] **B21 implementation:** Make reservations transactional, preserve uncertain exposure across restart, and record redacted route and usage history.
- [x] **B22 implementation:** Exercise typed fallback, approval, restart, checkpoint reuse and independent V3 verification with synthetic providers.
- [x] **B23/B24 increments:** Add temporal cost buckets, health and probe output, repository performance cohorts and opt-in within-profile cost ranking.
- [x] **Routing acceptance matrix (`T25–T39`):** Consolidated end-to-end routing acceptance coverage in `tests/e2e/acceptance_routing_t25_t39_test.go` (`T25`–`T39` all green).
- [ ] **Hosted model qualification:** Local unassisted `orders-py` V3 (`examples/adapters/ollama-worker.py`), guided routed proxy (`TestLiveRoutedOllamaProxyRepair`), and live GitHub App sandbox PR cycle all pass on local Ollama `qwen2.5-coder:3b`; hosted repair probe (`MAINTAINER_TEST_HOSTED=1`) remains open pending paid API credentials.
- [x] Route an exact-head allowlisted CI failure into a V3 revision of the same fixture PR.
- [ ] **B23:** Qualify additional engine/provider mappings, GPU-aware admission, richer selectors and reconciliation against verified provider usage receipts.
- [ ] **B24:** Add review-time and regression measurements and evaluate multi-agent and fleet optimization after collecting scoped pilot data.
