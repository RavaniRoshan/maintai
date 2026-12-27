# Project Status

**Current Milestone:** M1 · Vertical Proof (Local Disconnected Slice Complete; Live GitHub & Daemon Queue Next)  
**Target Architecture:** Go modular monolith (`cmd/maintainer` + `internal/*`), SQLite (`modernc.org/sqlite`), Draft 2020-12 contracts (`contracts/`), isolated worktrees + `bwrap`/`podman`/`docker` sandboxes.

## Backlog Status Summary

| Item | Name | Status | Notes / Verification |
| --- | --- | --- | --- |
| B01 | Pilot fixture | Done (Fixture) | `tests/testdata/fixtures/orders-py` + held-out oracle `tests/testdata/oracles/orders-py/test_oracle_pagination.py`; `dirty-py` and `broken-import` fixtures added. Live external repo pilot remains open. |
| B02 | Profile probes | Done | Probed Go 1.27.2, `staticcheck`, Git 2.43, Python 3.12 / pytest 9.0.3, `bwrap` 0.9.0, Podman 4.9.3, Docker (unavailable), `codex-cli` 0.180.0 (`docs/B02-PROFILE-PROBES.md`). |
| B03 | Contracts | Done | `contracts/*.schema.json` verified byte-identical to `docs/spec/07-schemas.md`; strict YAML AST, Draft 2020-12 validation, path/cron rules, and effective policy resolution tested in `internal/policy`. |
| B04 | Local state | Done | `internal/state` implements SQLite WAL + `foreign_keys` migrations, idempotent `ApplyPlan`, canonical task dedup, lease fencing tokens, outbox, redacted audit, and SHA-256 artifacts. |
| B05 | Discovery | Done | `internal/inventory` runs read-only tracked discovery without hooks/scripts, detects missing service hints, generates deterministic plans, and refuses unconsented overwrites on `--export`. |
| B06 | Isolated worker | Done | `internal/workspace` clones isolated bare mirrors, materializes `.git`-free snapshots, runs `bwrap --unshare-net --unshare-pid` (plus `podman`/`docker` builders), enforces `writePaths`, rejects symlinks. |
| B07 | Grant and intake | Done | `internal/sources` ingests bounded `--file` and `--local` tasks with canonical SHA-256 dedup and durable grants. |
| B08 | Adapter | Done | `internal/engines` implements Adapter v1 stdin/NDJSON protocol validation, `ExecutableAdapter`, and `CodexAdapter` command translation/normalization. |
| B09 | Verifier | Done | `internal/evidence` splits `P` and `T`, detects test assertion weakening/skips (`T10`), classifies import/setup errors as inconclusive (`T09`), runs `B`/`B+T`/`B+P+T`, and grades V0–V4. |
| B10 | Delivery | Done | `internal/delivery` exports outbox-idempotent redacted local bundles (`patch.diff`, `evidence.json`, `report.md`, `metadata.json`) and tests guarded PR timeout reconciliation. |
| B11–B18 | Alpha & Release | Pending | Persistent daemon Unix socket, GitHub issue/PR polling & revisions, scoped memory & `.maintainer/knowledge/` + skills, live Codex/local LLM turn, offline kit, full `T01–T24` matrix. |
