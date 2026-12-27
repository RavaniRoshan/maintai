# Decisions Log

| ID | Date | Decision | Rationale | Reference |
| --- | --- | --- | --- | --- |
| D001 | 2026-12-27 | Modular monolith in Go 1.27 with `modernc.org/sqlite`, `yaml.v3`, `jsonschema/v6`, stdlib `flag` | CGo-free Linux amd64/arm64 portability, strict schema/AST control, minimal dependency surface | [ADR 0001](adr/0001-module-monolith-and-dependencies.md) |
| D002 | 2026-12-27 | Layered `SandboxExecutor` (`bwrap` / `podman` / `docker`) and strict `P`/`T` counterfactual split | Enables real kernel network/mount isolation on hosts without Docker daemon while preparing OCI containers; enforces V3 integrity | [ADR 0002](adr/0002-sandbox-and-verification-split.md) |
| D003 | 2026-12-27 | Controlled local fixtures replace external repo/paid model calls during initial offline verification | Prompt §6 & §9 forbid unapproved external PRs/paid charges; fixture validation is clearly distinguished from live pilot runs | `docs/spec/03-roadmap-and-backlog.md` |
| D004 | 2026-12-27 | `bwrap` sandbox mounts explicit toolchain dirs RO with `PYTHONUSERBASE` while isolating `HOME`, `/tmp`, and `/home` | Enables local `pytest`, `go`, and `node` inside `--unshare-net --unshare-pid` without exposing user home secrets (`~/.ssh`, `~/.codex`) or `/tmp` sentinels | `internal/workspace/sandbox.go` |
| D005 | 2026-12-27 | Counterfactual verifier parses pytest `--junitxml`, `go test -json`, and `node --test --test-reporter=tap` | Keeps `WorkDir` clean while capturing exact per-test inventories across Python, Go, and Node | `internal/evidence/` |
| D006 | 2026-12-27 | Owner-only Unix domain socket (`SO_PEERCRED`) + `flock` writer lock + SQLite idempotency keys | Prevents actor spoofing and concurrent SQLite writer collisions across direct CLI and daemon workers | [ADR 0003](adr/0003-daemon-ipc-and-coordination.md) |
| D007 | 2026-12-27 | Scoped observations (`Untrusted: true`), `.maintainer/knowledge/` provenance, and SHA-256 skill grants | Prevents cross-scope data leakage and silent execution of modified repository skills | [ADR 0004](adr/0004-knowledge-trust-and-portability.md) |
