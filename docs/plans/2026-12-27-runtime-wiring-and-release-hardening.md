# Runtime Wiring, Podman Qualification & Release Blockers Implementation Plan

> **For agentic workers:** Follow strict TDD (write failing test first, watch fail, write minimal code, verify with `-race`, refactor) and keep package dependencies strictly unidirectional per `docs/spec/02-technical-design.md` (§12).

**Goal:** Close every remaining software wiring gap, Podman rootless container bug, release-blocker failure drill (§34), and open-source packaging/CI prerequisite (`linux/amd64` + `linux/arm64` cross-build, `LICENSE`, `Containerfile`, CI) prior to operator hardware/pilot execution.

**Architecture:**
- `internal/workspace`: enforce case-colliding path detection against both candidate diff and pinned base tree in `CollectDiff`; add `--userns=keep-id` for rootless `podman` in `buildContainerArgs` and bind-mount `ScratchDir/home:/sandbox-home:rw` so isolated container test artifacts reach host verifiers cleanly.
- `internal/sources` & `internal/delivery`: classify GitHub `401`/`403` token errors as `ExitAuthDenied`; implement concrete REST v3 `HTTPGitHubPRClient` (`FindPRByMarker`, `CreatePR`, `GetPRStatus`) and redact all `VerificationEvidence` text prior to DB/bundle persistence.
- `internal/runtime` & `internal/control`: wire `.maintainer/skills/` trust checks (`VerifySkillTrust`), `.maintainer/knowledge/` + scoped observations (`RetrieveObservations`/`RecordObservation`), `Apply` schedule persistence (`UpsertSchedule`), daemon background `RunScheduleTick` loop, GitHub issue resolution (`SetGitHubClient` / `solve <num>`), and `maintainer --version`.
- `tests/e2e` & packaging: add `tests/e2e/release_blockers_test.go` covering every additional release blocker in `docs/spec/04-acceptance-and-release.md` (§34), offline rootless `podman` integration test (`TestPodmanRootlessSandboxOffline`), `LICENSE`, `THIRD_PARTY_NOTICES.md`, `Containerfile`, `.github/workflows/ci.yml`, and `Makefile` `build-arm64` target.

**Tech Stack:** Go 1.27.2 (`modernc.org/sqlite`, `yaml.v3`, `jsonschema/v6`), `bwrap` 0.9.0, `podman` 4.9.3 (rootless), Python 3.12 / `pytest` 9.0.3, Node `v24.21.0`.

**Spec:** `docs/spec/02-technical-design.md`, `docs/spec/03-roadmap-and-backlog.md`, `docs/spec/04-acceptance-and-release.md`.

## Global Constraints
- Never execute repo hooks, git filters, submodules, or scripts during `init`, `validate`, `plan`, or `apply`.
- Keep package imports strictly unidirectional (`internal/core` -> `state`/`policy` -> ... -> `runtime` -> `control` -> `cmd/maintainer`).
- Redact credentials/tokens before SQLite persistence, API error emission, local logs, and exported bundle files.
- Never allow agents to self-certify success; enforce independent counterfactual verification (`B`, `B+T`, `B+P+T`).

## Review Focus
1. Rootless Podman container writes fail unless `--userns=keep-id` is supplied and bind-mount `/sandbox-home` preserves JUnit outputs.
2. Candidate diffs creating files that differ only by case (or colliding with committed base tree paths on case-insensitive FS) must be rejected before verification.
3. Tampered `.maintainer/skills/*` must fail closed (`ExitAuthDenied`) before invoking any agent adapter in `runtime.Service`.
4. GitHub HTTP `401`/`403` token failures must return `ExitAuthDenied` without corrupting watermarks or creating duplicate tasks.
5. `Apply` must register `scheduleUTC` entries idempotently and `StartDaemonServer` must run background ticks cleanly without goroutine leaks on shutdown.
