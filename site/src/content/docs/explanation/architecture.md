---
title: Modular Monolith Architecture
description: Package boundaries, unidirectional dependencies, SQLite WAL state management, and Unix socket daemon design.
---

Maintainer Agents is structured as a Go modular monolith (`cmd/maintainer` + `internal/*`) backed by a single pure-Go SQLite database (`modernc.org/sqlite`). No internal package may import another package laterally or bypass public interfaces to mutate another module's tables.

## Unidirectional dependency layers

| Layer | Packages | Responsibility |
| --- | --- | --- |
| **Domain Core** | `internal/core` | Domain types, redacted typed errors, deterministic clock, exit codes (`0,2,3,4,5,6,7`) |
| **Persistence** | `internal/state` | SQLite WAL transactions, migrations, task state, lease fencing, sorted path locks, outbox, audit |
| **Policy & Contracts** | `internal/policy`, `contracts` | Strict YAML AST validation, embedded Draft 2020-12 JSON schemas, effective policy resolution |
| **Discovery & Sandbox** | `internal/inventory`, `internal/workspace` | Hook-free repo discovery, detached Git worktrees, `bwrap`/`podman`/`docker` sandboxes, case-safe diff capture |
| **Memory & Engines** | `internal/knowledge`, `internal/providers`, `internal/engines` | Scoped observations, skill hash grants, Adapter v1 NDJSON stream, Codex CLI, OpenAI-compatible HTTP adapters |
| **Verification** | `internal/evidence` | Independent counterfactual verifier (`B`, `B+T`, `B+P+T`), Go/Node/Pytest parsers, suite integrity checks |
| **Sources & Delivery** | `internal/sources`, `internal/delivery` | Local intake, GitHub poller, RS256 GitHub App token provider, local outbox, guarded PR publisher |
| **Orchestration & Control** | `internal/runtime`, `internal/control`, `cmd/maintainer` | Task state machine, checkpoint portability, daemon Unix socket (`SO_PEERCRED`), CLI (`--json`) |

## Operational concurrency & crash safety

- **Lease fencing:** Every execution holds a monotonically fenced lease stored in SQLite; stale workers cannot finalize runs after lease expiration or restart.
- **Path locks:** Concurrent runs targeting overlapping `writePaths` acquire deterministically sorted `path_locks` before execution.
- **Budget reservations:** Inference time and cost headroom are reserved before dispatching model work and reconciled cleanly on completion or operator-confirmed cancellation.
- **Owner-only daemon:** Background mode listens on a Unix domain socket enforcing `SO_PEERCRED` UID matching with `flock` lockfiles and idempotent shutdown.
