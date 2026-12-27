# Session Handoff

**Date:** 2026-12-27  
**Session:** 2 (`/goal` Execution of B11–B18)

## Implemented State
All software backlog items **B01–B18** are implemented and verified against local fixtures and host sandboxes:
- **B11 · Daemon & §25 API (`internal/control`):** Owner-only Unix domain socket (`0600`, Linux `SO_PEERCRED` peer UID verification, rejecting user-supplied `X-Actor`), `flock` single-writer lock with transparent CLI forwarding, HTTP/JSON §25 endpoints (`/v1/health`, `/v1/plans`, `/v1/applications`, `/v1/tasks`, `/v1/tasks/{id}`, `/v1/tasks/{id}/actions`, `/v1/events`, `/v1/control`), `Idempotency-Key` payload-digest replay & `409` conflict checks, async `202` task execution, and CLI subcommands (`daemon start|stop|health`, `pause`, `cancel`, `resume`, `memory`, `backup`, `bundle`).
- **B12–B13 · GitHub Intake, Cron & PR Ownership (`internal/sources`, `internal/policy`, `internal/delivery`, `internal/runtime`):** Conditional GitHub REST client (`HTTPGitHubClient`) + `ProcessGitHubPoll` (activation watermark preventing backlog sweep, untrusted triage in `investigate` mode, trusted `maintainer:fix` grant & immediate revocation on `unlabeled`), `EvaluateAutoFixEligibility`, UTC `NextCronRun` / `EvaluateCronCatchUp` + `RunScheduleTick` (at most one bounded catch-up), and `EvaluatePRLifecycle` (in-scope revisions, scope-expansion `waiting` pause, merged vs unmerged-closed termination).
- **B14 · Coordination & Budgets (`internal/state`, `internal/runtime`):** Sorted `path_locks` conflict enforcement, atomic `ReserveBudget` / `SettleReservation` blocking unmetered runs when `maxCostMicrosUSD` is configured, `InvalidateStaleEvidence` on base advance, `RecoverAfterRestart`, `PauseAll`, `ResumeAll`, `CancelAll`.
- **B15 · Knowledge & Skills (`internal/knowledge`):** Redacted scope-filtered observations (`Untrusted: true`), `.maintainer/knowledge/*.md` provenance discovery & portable export (excluding raw observations), `.maintainer/skills/*` SHA-256 trust verification invalidating on any file change.
- **B16 · Multi-Language & Checkpoint Portability (`internal/evidence`, `internal/runtime`):** `go test -json` (`calc-go`) and `node --test --test-reporter=tap` (`calc-node`) counterfactual verification profiles plus `ResumeTask` cross-engine replay without prior private session state.
- **B17–B18 · Offline Kit, Backup/Restore, Docs & Acceptance Matrix:** `ExportOfflineKit` / `VerifyOfflineKit` (`SHA256SUMS`), `CheckModelEndpoint` loopback enforcement & endpoint-loss pause without external fallback, `VACUUM INTO` consistent backups & paused `RestoreBackup`, `docs/OPERATING-GUIDE.md`, ADRs `0003`/`0004`, and `tests/e2e/acceptance_t01_t24_test.go`.

## Honest Qualification Boundaries
1. **Fixture vs. Live Real-World Runs:** Automated acceptance tests (`T01–T24`) validate against controlled local repos (`orders-py`, `dirty-py`, `broken-import`, `calc-go`, `calc-node`), `fixture-agent.py`, `httptest.Server`, and `bwrap` namespaces. Live external GitHub App runs, live `codex exec` / local LLM inference throughput, preloaded `podman`/`docker` OCI image execution, `linux/arm64` hardware builds, and the 25-case human effort pilot (`docs/spec/05-pilot-worksheet.md`) remain to be executed on target operator infrastructure.

## Next Recommended Actions
1. Provision target `linux/amd64` and `linux/arm64` container images (`podman`/`docker`) and run a live `codex exec` / local inference endpoint qualification test against an isolated sandbox fixture.
2. Execute and record the 25-case paired pilot in `docs/spec/05-pilot-worksheet.md` with consenting pilot repositories and complete license review before public release.
