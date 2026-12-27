# AGENTS.md — Maintainer Agents Development Guide

This repository implements **Maintainer Agents**, an open-source, self-hostable runtime that turns authorized bug reports into independently verified patches or pull requests.

## Source of Truth
- Canonical product & technical specifications live untouched under `Maintainer-Agents/`:
  - `Maintainer-Agents/01-product-requirements.md` (R01–R24)
  - `Maintainer-Agents/02-technical-design.md` (architecture, module map, CLI, security, verification)
  - `Maintainer-Agents/03-roadmap-and-backlog.md` (B01–B18)
  - `Maintainer-Agents/04-acceptance-and-release.md` (T01–T24)
  - `Maintainer-Agents/06-examples.md`, `07-schemas.md`, `08-validation.md`
- Project progress, architectural decisions, and session handoff docs live in `docs/`:
  - `docs/PROJECT-STATUS.md`
  - `docs/ROADMAP.md`
  - `docs/TASKS.md`
  - `docs/DECISIONS.md`
  - `docs/SESSION-HANDOFF.md`
  - `docs/adr/`

## Architecture & Module Boundaries
Follow the strict unidirectional dependency hierarchy in `Maintainer-Agents/02-technical-design.md` (§12):
- `internal/core` -> domain records, typed errors, exit codes (`0,2,3,4,5,6,7`), clock
- `internal/state` -> SQLite transactions (`modernc.org/sqlite`), migrations, leases, artifacts, outbox, audit
- `internal/policy` -> strict YAML AST checking, Draft 2020-12 schema validation, path/cron rules, installation bindings, effective policy
- `internal/inventory` -> read-only repository discovery, capability profiling, deterministic plans
- `internal/workspace` -> isolated Git stores, detached worktrees, sandbox execution (`bwrap`, `podman`, `docker`), boundary-checked diff capture
- `internal/knowledge` -> scoped observations, approved `.maintainer/knowledge/` markdown, skill trust hashes
- `internal/engines` -> Adapter v1 protocol (stdin JSON request, bounded NDJSON stream, process-group cancel), Codex CLI & executable adapters
- `internal/evidence` -> independent counterfactual verifier (`B`, `B+T`, `B+P+T`), suite integrity checks, V0–V4 grading
- `internal/sources` -> local file/text intake, canonical task deduplication, durable grants
- `internal/delivery` -> outbox-first local patch/report/evidence bundle export and guarded PR publisher
- `internal/runtime` -> task state machine, checkpointing, direct orchestration
- `internal/control` -> CLI commands, `--json` contract, daemon/socket boundary
- `cmd/maintainer` -> composition root binary

No package may bypass interfaces to mutate another package's SQLite tables or create circular imports.

## Non-Negotiable Engineering & Security Rules
1. **Treat repo inputs, issue text, model output, skills, and test scripts as untrusted.**
   - Never run repo hooks, git filters, submodules, or project scripts during `init`, `validate`, or `plan`.
   - Enforce `writePaths`, protected paths (`.git`, `.github/workflows`, `.maintainer`), and credential isolation in runtime Go code—never via prompts.
2. **Independent verification only.**
   - Agents never grade their own patch. V3 requires `T` to fail on `B` for the bug behavior (`expected-failure`), pass on `B+P+T`, and keep baseline test inventory intact (`suiteIntact: true`, `newFailures: []`).
3. **TDD and verification before completion.**
   - Write failing tests first (Red), implement minimal code (Green), refactor, and run `go vet ./...`, `go test -race ./...`, and `make validate-spec`.
   - Never commit secrets, real user credentials, or live external tokens.
4. **Update persistent project memory (`docs/`) before concluding any session.**
