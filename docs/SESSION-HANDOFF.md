# Session Handoff

**Date:** 2026-12-27  
**Session:** 1 (Greenfield Foundation & First Local Vertical Slice)

## Implemented State
The Go module (`github.com/RavaniRoshan/maintai`) is initialized and implements a working disconnected local vertical slice covering backlog items **B01–B10**:
- **CLI Binary (`cmd/maintainer` + `internal/control` + `internal/runtime`):** Supports `init`, `validate`, `plan`, `apply`, `solve`, `status`, and `logs` with global `--json` and spec exit codes (`0, 2, 3, 4, 5, 6, 7`).
- **Contracts & Policy (`contracts/` + `internal/core` + `internal/policy`):** Byte-identical schemas from `docs/spec/07-schemas.md`, strict YAML AST validation, path traversal/case-collision/protected-path checks, UTC cron validation, installation binding separation, and effective policy intersection.
- **Persistence (`internal/state`):** Pure-Go SQLite (`modernc.org/sqlite`) with WAL mode, foreign keys, versioned migrations, idempotent plan application, canonical task deduplication, monotonically increasing lease fencing tokens, outbox idempotency, redacted audit logs, and SHA-256 artifact tracking.
- **Discovery, Isolation, Engine, Verification, Delivery (`internal/{inventory,workspace,sources,engines,evidence,delivery}`):** Read-only git discovery without executing hooks/scripts; isolated bare mirror + `.git`-free snapshots executed inside Linux `bwrap --unshare-net --unshare-pid` (with `podman`/`docker` argument builders); Adapter v1 NDJSON validation + Codex CLI wrapper; counterfactual `B` / `B+T` / `B+P+T` verification using pytest JUnit XML parsing, assertion-tamper detection, and setup-error classification; outbox-first local bundle export (`patch.diff`, `evidence.json`, `report.md`, `metadata.json`).

## Key Distinctions & Open Limitations
1. **Fixture vs. Live Real-World Validation:** End-to-end automated verification used controlled local fixtures (`tests/testdata/fixtures/orders-py`, `tests/testdata/adapters/fixture-agent.py`) and the held-out oracle (`tests/testdata/oracles/orders-py/test_oracle_pagination.py`) to avoid unapproved external GitHub writes or paid model API charges. Live `codex exec` turns, local LLM servers (`ollama`/`lmstudio`), OCI container runs (`podman` with a loaded image), and GitHub App PR publication remain unexecuted.
2. **Host Environment Findings (`docs/B02-PROFILE-PROBES.md`):** `bwrap 0.9.0` works natively (`--unshare-net --unshare-pid` with `PYTHONUSERBASE` pass-through for local pytest); `podman 4.9.3` is rootless-ready with zero local images; `/home/shiva/.local/bin/docker` points to a missing path and no Docker daemon runs.
3. **Daemon / Multi-Agent / Knowledge Deferred to B11+:** `daemon start|stop`, `pause`, `cancel`, `resume`, `memory`, `internal/knowledge`, GitHub polling, and `Node`/`Go` test inventory parsers are not yet implemented.

## Next Recommended Task
Implement **B11 · Service** (`maintainer daemon start|stop`, owner-only local Unix socket transport matching §25, `pause --all`, `cancel --all`, `resume`, and `idempotency_keys` request deduplication) followed by **B12 · Intake** and **B15 · Context**.
