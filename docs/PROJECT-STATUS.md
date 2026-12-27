# Project Status

**Current Milestone:** M3 Software, Podman Qualification & Release Blockers Complete (Live External Models & ARM64 Hardware Remaining)
**Target Architecture:** Go modular monolith (`cmd/maintainer` + `internal/*`), SQLite (`modernc.org/sqlite`), Draft 2020-12 contracts (`contracts/`), isolated worktrees + `bwrap`/`podman`/`docker` sandboxes, Unix domain socket daemon (`SO_PEERCRED`).

## Backlog & Hardening Status (B01–B18 + §34)

| Item | Name | Status | Verification / Notes |
| --- | --- | --- | --- |
| B01–B10 | Vertical slice | Done (Fixture) | `orders-py` (+ held-out oracle), `dirty-py`, `broken-import`, `calc-go`, `calc-node`, `bwrap`, outbox/PR reconciliation. Live pilot remains open in `docs/spec/05-pilot-worksheet.md`. |
| B11 | Service | Done | Owner-only Unix socket (`SO_PEERCRED`, Linux `UNIX_PATH_MAX` compact fallback + symlink, `flock`), `sync.Once` idempotent `Shutdown` + `<-srv.Done()` background exit, `daemon.log` capture, §25 HTTP/JSON API, idempotency replay/409, background `RunScheduleTick`, subprocess `--async` daemon CLI (`T13`). |
| B12 | Intake | Done | Conditional `HTTPGitHubClient`, `401`/`403` `ExitAuthDenied`, `Apply` `scheduleUTC`, `Solve <issue>` + `PollGitHubOnce` (`persistDiscovery` repo upsert), UTC cron catch-up (`T05`–`T08`). |
| B13 | Review | Done | `HTTPGitHubPRClient` (`FindPRByMarker`, `CreatePR`, `GetPRStatus`), guarded PR link on GitHub solve, `EvaluatePRLifecycle` scope-expansion/closure gates (`T12`). |
| B14 | Coordination | Done | Sorted `path_locks`, atomic `ReserveBudget` + `ReleaseReservation` pre-flight safety, base-drift evidence invalidation, restart crash recovery. |
| B15 | Context | Done | `executeTaskPipeline` enforces `VerifySkillTrust` before budget reservation, injects `.maintainer/knowledge/` + scoped `Untrusted: true` observations (`T20`–`T22`), and records redacted post-run observations. |
| B16 | Portability | Done | `ResumeTask` cross-engine checkpoint replay (`T19`) + Go & Node counterfactual verification profiles. |
| B17 | Offline kit | Done | `ExportOfflineKit` / `VerifyOfflineKit` (`SHA256SUMS`) + `CheckModelEndpoint` loopback enforcement & endpoint-loss pause (`T14`); rootless `podman` `--network=none` offline test passes. |
| B18 + §34 | Release & Packaging | Done (Software & amd64) | Case-colliding diff checks, full evidence/log/bundle redaction, `tests/e2e/release_blockers_test.go`, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `Containerfile`, CI workflow, and static `linux/arm64` cross-build (`make build-arm64`). Live external pilot, local LLM weights, and ARM64 hardware runs remain operator environment steps. |
