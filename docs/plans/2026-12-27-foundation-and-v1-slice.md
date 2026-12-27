# Foundation & First Vertical Slice Implementation Plan

> **For agentic workers:** Execute task-by-task using TDD (`test-driven-development`). Every step writes a failing test first, verifies it fails, implements the minimal code, verifies it passes, and checks `-race` and `go vet`.

**Goal:** Establish the Go project foundation and deliver a tested, offline-capable end-to-end local maintenance workflow (`maintainer init`, `validate`, `plan`, `apply`, `solve --file`, `status`, `logs`) covering backlog items B01 through B10.

**Architecture:** Modular monolith in Go (`cmd/maintainer` + `internal/{core,state,policy,inventory,workspace,engines,evidence,sources,delivery,runtime,control}`) with strict unidirectional package dependencies, pure-Go SQLite persistence (`modernc.org/sqlite`), Draft 2020-12 schema enforcement (`contracts/`), git worktree + Linux `bwrap`/`podman`/`docker` isolation, Adapter v1 NDJSON protocol + Codex CLI adapter, and counterfactual `B` / `B+T` / `B+P+T` verification.

**Tech Stack:** Go 1.27.2, `gopkg.in/yaml.v3` v3.0.1, `github.com/santhosh-tekuri/jsonschema/v6` v6.0.3, `modernc.org/sqlite` v1.60.1, `github.com/google/uuid` v1.6.0, Git 2.43, Bubblewrap 0.9.0 / Podman 4.9.3, Python 3 / pytest (fixtures).

**Spec:** `docs/spec/01-product-requirements.md`, `02-technical-design.md`, `03-roadmap-and-backlog.md`, `04-acceptance-and-release.md`, `06-examples.md`, `07-schemas.md`, `08-validation.md`.

## Global Constraints
- Go module `github.com/RavaniRoshan/maintai`; packages live under `internal/<id>` with colocated `*_test.go` files.
- Canonical schemas in `contracts/` must remain byte-identical to fenced JSON blocks in `docs/spec/07-schemas.md`.
- Exit codes: `0` success, `2` invalid arguments/config, `3` missing capability, `4` authorization denied/required, `5` resource limit, `6` verification/execution blocked, `7` external state uncertain.
- Global `--json` emits structured JSON on stdout, diagnostics on stderr, never prompts interactively.
- Never execute repo code, git hooks, filters, or network calls during `init`, `validate`, or `plan`.
- Never allow agents to self-grade, skip tests, weaken assertions, or touch paths outside `writePaths`.

## Review Focus
1. Hostile YAML/JSON inputs: duplicate keys, YAML anchors/aliases, custom tags, oversize payloads, unknown fields, and invalid schema transitions (e.g. `ready` with `V2`, `investigate` with `writePaths`).
2. Path safety & sandbox escape: `..` traversal, symlinks outside repo root, case-colliding paths, protected paths (`.git`, `.github/workflows`, `.maintainer`), and git hooks/credential helpers inside worktrees.
3. Dirty working trees: `init` / `solve` on dirty checkouts must never borrow uncommitted changes or mutate working tree files; `init --export` must refuse silent overwrite without consent.
4. Verification cheating & setup masks: modified/deleted existing test assertions, added skips, `ModuleNotFoundError`/syntax errors masquerading as `expected-failure`, or new failures ignored.
5. Crash & duplicate submission resilience: duplicate `solve` reuses nonterminal canonical task; repeated `apply` is idempotent; stale plan IDs are rejected; outbox export avoids duplicate side effects.

---

### Task 1 (B01 + B02): Pilot Fixtures & Environment Profile Probes
**Files:**
- Create: `tests/testdata/fixtures/orders-py/...` (buggy pagination repo factory files + held-out oracle `tests/testdata/oracles/orders-py/` + direct-agent baseline log)
- Create: `tests/testdata/fixtures/dirty-py/...` (dirty repo with misleading `Makefile`/setup script and missing DB hint for T01)
- Create: `tests/testdata/fixtures/broken-import/...` (fixture triggering missing-module setup error for T09)
- Create: `tests/testdata/adapters/fixture-agent.py` (deterministic Adapter v1 executable test double covering `orders-py`, tampered-test, unreproduced-draft, malformed-stream, timeout/cancel cases)
- Create: `docs/B02-PROFILE-PROBES.md`
- Test: `testdata/fixtures_test.go` (verifies base `orders-py` passes existing tests, fails oracle test; patched oracle passes all)

### Task 2 (B03): Core Domain Types & Contract/Policy Validation
**Files:**
- Create: `contracts/maintainer.schema.json`, `contracts/request.schema.json`, `contracts/event.schema.json`, `contracts/evidence.schema.json`
- Create: `internal/core/types.go`, `internal/core/errors.go`, `internal/core/clock.go`
- Create: `internal/policy/yaml.go`, `internal/policy/schema.go`, `internal/policy/paths.go`, `internal/policy/cron.go`, `internal/policy/installation.go`, `internal/policy/effective.go`
- Test: `internal/core/errors_test.go`, `internal/policy/policy_test.go`
- **Produces:** Typed errors/exit codes, `ParseManifest`, `ValidateRequest`, `ValidateEvent`, `ValidateEvidence`, `LoadInstallation`, `ResolveEffectivePolicy`, `ValidateWritePath`, `ValidateCronUTC`.

### Task 3 (B04): Local State (SQLite + Migrations + Artifacts)
**Files:**
- Create: `internal/state/db.go`, `internal/state/migrations.go`, `internal/state/store.go`, `internal/state/artifacts.go`
- Test: `internal/state/store_test.go`
- **Consumes:** `internal/core`
- **Produces:** `OpenStore`, transactional CRUD for `repositories`, `agents`, `plans`, `grants`, `tasks`, `executions`, `leases`, `evidence`, `ledger`, `outbox`, `audit`, `idempotency_keys`, plus `ArtifactStore`.

### Task 4 (B05): Read-Only Discovery & Deterministic Planner
**Files:**
- Create: `internal/inventory/discover.go`, `internal/inventory/plan.go`
- Test: `internal/inventory/discover_test.go`
- **Consumes:** `internal/core`, `internal/policy`, `internal/state`
- **Produces:** `DiscoverRepository`, `BuildPlan`, `ExportManifest`.

### Task 5 (B06): Isolated Git Worktree & Sandbox Executor
**Files:**
- Create: `internal/workspace/git.go`, `internal/workspace/sandbox.go`, `internal/workspace/diff.go`
- Test: `internal/workspace/workspace_test.go`
- **Consumes:** `internal/core`, `internal/policy`
- **Produces:** `PrepareWorktree`, `SandboxExecutor` (`bwrap` / `podman` / `docker`), `CollectDiff`, `ApplyPatchToCleanTree`.

### Task 6 (B07 + B08): Sources, Grants & Engine Adapters (Executable v1 + Codex)
**Files:**
- Create: `internal/sources/local.go`
- Create: `internal/engines/adapter.go`, `internal/engines/executable.go`, `internal/engines/codex.go`
- Test: `internal/sources/local_test.go`, `internal/engines/engines_test.go`
- **Consumes:** `internal/core`, `internal/policy`, `internal/state`, `internal/workspace`
- **Produces:** `IngestLocalTask`, `Adapter` interface, `ExecutableAdapter`, `CodexAdapter`.

### Task 7 (B09 + B10): Counterfactual Verifier & Disconnected Delivery
**Files:**
- Create: `internal/evidence/split.go`, `internal/evidence/junit.go`, `internal/evidence/verifier.go`
- Create: `internal/delivery/local.go`, `internal/delivery/github.go`
- Test: `internal/evidence/verifier_test.go`, `internal/delivery/delivery_test.go`
- **Consumes:** `internal/core`, `internal/policy`, `internal/state`, `internal/workspace`
- **Produces:** `VerifyCandidate`, `ExportLocalBundle`, `Publisher` boundary.

### Task 8: Runtime Orchestrator, CLI, and Black-Box E2E Suite
**Files:**
- Create: `internal/runtime/service.go`
- Create: `internal/control/cli.go`
- Create: `cmd/maintainer/main.go`
- Create: `tests/e2e/workflow_test.go`
- Test: `internal/runtime/service_test.go`, `internal/control/cli_test.go`, `tests/e2e/workflow_test.go`
- **Consumes:** All internal packages following §12 dependency order.
- **Produces:** Complete `maintainer` CLI binary and passing unit + `-race` + integration E2E tests.
