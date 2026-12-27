# Tasks

Tracked against `docs/spec/03-roadmap-and-backlog.md` and `docs/spec/04-acceptance-and-release.md`:

- [x] Initialize git repository, Go module (`go.mod`), `Makefile`, `.gitignore`, `AGENTS.md`, ADRs, and project memory layout.
- [x] **B01–B10:** Fixtures, host probes, contracts, SQLite state, read-only discovery, `bwrap` workspace isolation, local intake, Adapter v1 + Codex wrapper, counterfactual `pytest` verifier, outbox-first local bundle & guarded PR boundary.
- [x] **B15 · Context:** `internal/state` v2 migrations, scoped observations (`T20`), `.maintainer/knowledge/` portable exports (`T21`, `T23`), `.maintainer/skills/` SHA-256 trust (`T22`).
- [x] **B14 · Coordination:** Path-prefix locks, atomic budget reservations & unknown-cost ceiling halt, base-drift evidence invalidation, restart recovery (`T16`, `T17`, `T18`).
- [x] **B16 · Portability:** Go (`go test -json`) + Node (`node --test` TAP) verification profiles and cross-engine `ResumeTask` checkpoint replay (`T19`).
- [x] **B12–B13 · Intake & Review:** GitHub polling with watermarks, untrusted triage, trusted label grants/revocations, `auto-confirmed` rules, UTC cron catch-up, and PR revision/scope-expansion/closure lifecycle (`T05`–`T08`, `T12`).
- [x] **B11 · Service:** Owner-only Unix domain socket daemon (`SO_PEERCRED`, `flock`), §25 HTTP/JSON API + idempotency keys, async `202` runs, `daemon`, `pause`, `cancel`, `resume`, `memory`, `backup`, `bundle` CLI (`T13`).
- [x] **B17 · Offline Kit:** `bundle export|verify` (`SHA256SUMS`) and `CheckModelEndpoint` loopback enforcement & endpoint-loss pause without external fallback (`T14`).
- [x] **B18 · Acceptance & Docs:** Consistent `VACUUM INTO` backup & paused restore (`T23`), `T01–T24` automated acceptance suite (`tests/e2e/acceptance_t01_t24_test.go`), `docs/OPERATING-GUIDE.md`, ADRs `0003` & `0004`.
- [x] **Runtime Wiring, Podman & §34 Release Blockers:** Wired `VerifySkillTrust` / `.maintainer/knowledge/` / scoped observations into `executeTaskPipeline` (`ReleaseReservation` on pre-flight abort); wired `Apply` `scheduleUTC` registration, `DaemonServer` background tick loop, `Solve <issueNum>`, and `HTTPGitHubPRClient`; fixed rootless `podman` (`--userns=keep-id`, `/sandbox-home` bind mount) with `TestPodmanRootlessSandboxOffline`; added candidate diff case-collision guard, `401`/`403` token denial (`ExitAuthDenied`), `tests/e2e/release_blockers_test.go`, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `Containerfile`, `.github/workflows/ci.yml`, `make build-arm64`, and `--version`.

## Remaining External / Hardware Qualification (Outside Local Automated Fixtures)
- [ ] Run paired 25-case real-world pilot (`docs/spec/05-pilot-worksheet.md`) against consenting external repositories and authorized live models.
- [ ] Execute `bin/maintainer-linux-arm64` and loaded container images (`Containerfile`) on physical `linux/arm64` hardware, and run live `codex exec` / local LLM inference once model weights are pulled to `ollama`.
