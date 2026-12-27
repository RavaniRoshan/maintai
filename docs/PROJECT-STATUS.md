# Project Status

**Current Milestone:** M3 baseline software, amd64 Podman/Docker qualification, and unassisted live local Ollama V3 repair complete. Hosted endpoint, live GitHub pilot, and ARM64 hardware remain open.
**Target Architecture:** Go modular monolith (`cmd/maintainer` + `internal/*`), SQLite (`modernc.org/sqlite`), Draft 2020-12 contracts (`contracts/`), isolated worktrees + `bwrap`/`podman`/`docker` sandboxes, Unix domain socket daemon (`SO_PEERCRED`).

## Backlog & Hardening Status (B01–B18 + §34)

| Item | Name | Status | Verification / Notes |
| --- | --- | --- | --- |
| B01–B10 | Vertical slice | Done (Fixture) | `orders-py` (+ held-out oracle), `dirty-py`, `broken-import`, `calc-go`, `calc-node`, `bwrap`, outbox/PR reconciliation. Live pilot remains open in `docs/spec/05-pilot-worksheet.md`. |
| B11 | Service | Done | Owner-only Unix socket (`SO_PEERCRED`, Linux `UNIX_PATH_MAX` compact fallback + symlink, `flock`), `sync.Once` idempotent `Shutdown` + `<-srv.Done()` background exit, `daemon.log` capture, §25 HTTP/JSON API, idempotency replay/409, background `RunScheduleTick`, subprocess `--async` daemon CLI (`T13`). |
| B12 | Intake | Done | Conditional `HTTPGitHubClient`, `401`/`403` `ExitAuthDenied`, `Apply` `scheduleUTC`, `Solve <issue>` + `PollGitHubOnce` (`persistDiscovery` repo upsert), UTC cron catch-up (`T05`–`T08`). |
| B13 | Review | Verified on fixtures | Expected-head branch push, durable in-review state, exact-head review and CI intake, scoped manual revision and terminal closure. A mock GitHub repository fixture verified the same PR received a second V3 candidate. Live GitHub App qualification remains open. |
| B14 | Coordination | Done | Sorted `path_locks`, atomic `ReserveBudget` + `ReleaseReservation` pre-flight safety, base-drift evidence invalidation, restart crash recovery. |
| B15 | Context | Done | `executeTaskPipeline` enforces `VerifySkillTrust` before budget reservation, injects `.maintainer/knowledge/` + scoped `Untrusted: true` observations (`T20`–`T22`), and records redacted post-run observations. |
| B16 | Portability | Done | `ResumeTask` cross-engine checkpoint replay (`T19`) + Go & Node counterfactual verification profiles. |
| B17 | Offline kit | Done | `ExportOfflineKit` / `VerifyOfflineKit` (`SHA256SUMS`) + `CheckModelEndpoint` loopback enforcement & endpoint-loss pause (`T14`); rootless `podman` and `docker` `--network=none` offline V3 tests pass. |
| B18 + §34 | Release & Packaging | Done (Software & amd64) | Case-colliding diff checks, full evidence/log/bundle redaction, `tests/e2e/release_blockers_test.go`, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `Containerfile` (built & exercised in Docker `29.9.3`), CI workflow, and static `linux/arm64` cross-build (`make build-arm64`). Live external pilot, paid hosted/GitHub credentials, and ARM64 hardware runs remain operator environment steps. |

## Adaptive Model Routing and Escalation

The optional registry, OpenAI-compatible structured patch adapter, policy preview,
model pins, atomic inference reservations, approval and checkpoint escalation are
implemented. Direct CLI and daemon expose model inspection, explicit synthetic
probes, routing explanations and repository-scoped performance cohorts. Operators
can opt into historical ranking within the approved profile. Existing single-engine
installations continue to use Adapter v1.

The routing fixture reaches V3 after restart and model approval. A separate fixture
exercises local outage fallback with a denied cloud candidate. A guided live Ollama repair
through a loopback proxy (`TestLiveRoutedOllamaProxyRepair`) reached V3 after a controlled
503 outage (`250` input / `101` output tokens), AND an unassisted live Ollama repair
of `orders-py` via `examples/adapters/ollama-worker.py` (`TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle`,
`qwen2.5-coder:3b`) consistently reached `V3` (`911` input / `698` output tokens in `~16s`)
and passed the held-out B01 external oracle across repeated `-race` runs.
The hosted synthetic probe requires an authorized endpoint and credential. Live `CodexAdapter`
investigation with `codex exec --oss --local-provider ollama -m qwen2.5-coder:3b` inside
`bwrap` succeeds with zero approval warnings, while autonomous multi-step Codex OSS editing
still awaits a 7B+ tool-calling OSS or OpenAI API model. Full production qualification and
the complete routing acceptance matrix remain open. External fixed-engine model switching, GPU
quota enforcement and fleet coordination are also open. Review and allowlisted
CI feedback now feed model routing when an operator resumes the tracked task.

[R25–R29 design](spec/09-model-routing.md) · [T25–T39 acceptance](spec/04-acceptance-and-release.md#routing-acceptance) · [handoff](SESSION-HANDOFF.md)
