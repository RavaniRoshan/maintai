# Tasks

Active work queue tracked against `docs/spec/03-roadmap-and-backlog.md`:

- [x] Initialize git repository, Go module (`go.mod`), `Makefile`, `.gitignore`, `AGENTS.md`, ADRs, and project memory layout.
- [x] **B01 (Fixture):** Controlled pilot fixture (`tests/testdata/fixtures/orders-py`), held-out oracle (`tests/testdata/oracles/orders-py/`), `dirty-py`, `broken-import`, and deterministic adapter (`tests/testdata/adapters/fixture-agent.py`).
- [x] **B02:** Execute and document host capability/profile probes (`docs/B02-PROFILE-PROBES.md`).
- [x] **B03:** Extract `contracts/*.schema.json` and build `internal/core` + `internal/policy` with TDD.
- [x] **B04:** Build `internal/state` (SQLite schema migrations, store, artifact store) with TDD.
- [x] **B05:** Build `internal/inventory` (read-only discovery, capability profiling, plan generation) with TDD.
- [x] **B06:** Build `internal/workspace` (isolated git mirror, `bwrap`/`podman`/`docker` sandbox, diff bounds) with TDD.
- [x] **B07–B08:** Build `internal/sources` + `internal/engines` (local intake, Adapter v1 protocol, Codex adapter) with TDD.
- [x] **B09–B10:** Build `internal/evidence` + `internal/delivery` (counterfactual `B`/`B+T`/`B+P+T` verifier + outbox-first local bundle export & guarded PR boundary) with TDD.
- [x] **CLI & E2E:** Wire `internal/runtime`, `internal/control`, `cmd/maintainer`, and black-box `tests/e2e/workflow_test.go` (including held-out B01 oracle check).

## Next Work Queue (B11+)
- [ ] **B11 · Service:** Implement daemon mode (`maintainer daemon start|stop`), owner-only Unix socket server, `pause --all`, `cancel --all`, `resume`, and local API idempotency keys (§25).
- [ ] **B12 · Intake:** Implement GitHub issue/label polling, actor verification, and bounded UTC cron scheduling (`internal/sources` + `internal/runtime`).
- [ ] **B13 · Review:** Implement live GitHub App / PR revision lifecycle (`in-review`, scope-expansion pause, closure cleanup).
- [ ] **B14 · Coordination:** Multi-maintainer path-prefix locking, cumulative duration/budget ceilings, and crash/restart lease recovery tests.
- [ ] **B15 · Context:** Build `internal/knowledge` (scoped observations, `.maintainer/knowledge/` provenance, `.maintainer/skills/` trust digest invalidation).
- [ ] **B16–B18:** Live Codex CLI & local inference qualification, Node/Go verifier profiles, disconnected offline kit, and backup/restore drills.
