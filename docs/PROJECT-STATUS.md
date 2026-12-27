# Project Status

**Current Milestone:** M2/M3 Software Runtime & Acceptance Matrix Complete (Fixture & Local Host Verified; Live External Pilot Remaining)  
**Target Architecture:** Go modular monolith (`cmd/maintainer` + `internal/*`), SQLite (`modernc.org/sqlite`), Draft 2020-12 contracts (`contracts/`), isolated worktrees + `bwrap`/`podman`/`docker` sandboxes, Unix domain socket daemon (`SO_PEERCRED`).

## Backlog Status Summary (B01–B18)

| Item | Name | Status | Verification / Notes |
| --- | --- | --- | --- |
| B01 | Pilot fixture | Done (Fixture) | `orders-py` (+ held-out oracle), `dirty-py`, `broken-import`, `calc-go`, `calc-node`. Live external pilot remains open in `docs/spec/05-pilot-worksheet.md`. |
| B02 | Profile probes | Done | Go 1.27.2, `staticcheck`, Git 2.43, Python 3.12 / pytest 9.0.3, Node v24.21.0, `bwrap` 0.9.0, Podman 4.9.3, `codex-cli` 0.180.0 (`docs/B02-PROFILE-PROBES.md`). |
| B03 | Contracts | Done | `contracts/*.schema.json` + `examples/*` verified byte-identical to `docs/spec/`; strict YAML AST, path/cron, and policy checks in `internal/policy`. |
| B04 | Local state | Done | `internal/state` v1+v2 migrations (`memories`, `skill_grants`, `schedules`, `path_locks`, `task_events`, `daemon_state`, `idempotency_keys`) + backup/restore. |
| B05 | Discovery | Done | Read-only `init` and deterministic `plan` without executing project hooks/scripts; unconsented `--export` overwrite blocked. |
| B06 | Isolated worker | Done | Bare git mirror + `.git`-free snapshots + `bwrap --unshare-net --unshare-pid` (and `podman`/`docker` builders), toolchain RO mounts, `writePaths` + symlink checks. |
| B07 | Grant and intake | Done | `--file` / `--local` intake with canonical task deduplication and durable grants. |
| B08 | Adapter | Done | Adapter v1 stdin/NDJSON stream validation, `ExecutableAdapter`, and `CodexAdapter` command translation/normalization. |
| B09 | Verifier | Done | Counterfactual `B` / `B+T` / `B+P+T` verification across `pytest` (`--junitxml`), `go test -json`, and `node --test` TAP with tamper & setup detection. |
| B10 | Delivery | Done | Outbox-first local bundle export + `PublishGuardedPR` timeout reconciliation without duplicate PR creation. |
| B11 | Service | Done | Owner-only Unix socket daemon (`SO_PEERCRED`, `flock`), §25 local HTTP/JSON API, idempotency replay/409 conflict, `daemon`, `pause`, `cancel`, `resume`. |
| B12 | Intake | Done | GitHub REST + mockable issue event polling, activation watermark, untrusted triage, trusted label grants/revocations, `auto-confirmed` rules, UTC cron catch-up. |
| B13 | Review | Done | PR lifecycle evaluation (`EvaluatePRLifecycle`): in-scope revisions, scope-expansion `waiting` pause, merged vs unmerged-closed handling. |
| B14 | Coordination | Done | Sorted `path_locks` conflict blocking, atomic `ReserveBudget` + unknown-cost ceiling stop, base-drift evidence invalidation, restart recovery. |
| B15 | Context | Done | `internal/knowledge`: scoped redacted observations (`Untrusted: true`), `.maintainer/knowledge/*.md` discovery & portable export, `.maintainer/skills/` SHA-256 trust. |
| B16 | Portability | Done | `ResumeTask` cross-engine checkpoint replay (`T19`) + Go & Node counterfactual verification profiles. |
| B17 | Offline kit | Done | `ExportOfflineKit` / `VerifyOfflineKit` (`SHA256SUMS`) + `CheckModelEndpoint` loopback enforcement & endpoint-loss pause with zero external fallback (`T14`). |
| B18 | Release | Done (Code & Local Matrix) | `VACUUM INTO` consistent backup & paused restore, `docs/OPERATING-GUIDE.md`, `T01–T24` test coverage (`tests/e2e/acceptance_t01_t24_test.go`). Real external pilot & ARM64/container runs remain hardware/credential dependent. |
