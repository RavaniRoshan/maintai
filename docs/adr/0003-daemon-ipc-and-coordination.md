# ADR 0003: Owner-Only Unix Socket Daemon, Writer Locking, and Path/Budget Coordination

- **Status:** Accepted
- **Date:** 2026-12-27
- **Deciders:** Solo founder / Principal implementation engineer

## Context
`docs/spec/02-technical-design.md` (§11, §23, §25) requires a single-writer operational model shared between direct CLI invocations and a persistent background daemon, without opening a network listener by default, while enforcing idempotency, path-overlap serialization, lease fencing, and strict budget/unknown-cost safety.

## Decision
1. **Transport & Peer Identity (`internal/control`):** The daemon binds an owner-only (`0600`) Unix domain socket inside `0700` `MAINTAINER_HOME`. Every accepted connection is validated on Linux via `SO_PEERCRED` (`unix.GetsockoptUcred`) to reject non-matching UIDs (`403`) and derive the actor strictly from the transport; user-supplied `X-Actor` headers are rejected.
2. **Single-Writer Lock & Forwarding:** Direct CLI commands acquire an exclusive `flock` (`writer.lock`) when no daemon is active, and transparently route state-mutating/status requests over `maintainer.sock` when a daemon answers `/v1/health`.
3. **API Idempotency:** All mutating `POST /v1/*` routes enforce `Idempotency-Key` + SHA-256 request payload digest persistence in SQLite `idempotency_keys`, replaying matching requests and returning `409 Conflict` if a payload changes under an existing key.
4. **Path Prefix & Budget Fencing (`internal/state`, `internal/runtime`):** Tasks acquire sorted path-prefix locks (`path_locks`) and reserve `taskSeconds` atomically in SQLite `ledger` before execution. When a hard `maxCostMicrosUSD` ceiling is configured, any run reporting unknown cost (`costMicrosUSD: null`) blocks subsequent metered work rather than treating unknown cost as zero.

## Consequences
- Direct and daemon invocations share one authoritative SQLite state machine with zero split-brain writes.
- Closing a client during an async `POST /v1/tasks` (`202 Accepted`) never interrupts running daemon workers (`T13`).
- Non-Linux OS ports will require an OS-specific peer credential adapter alongside `SO_PEERCRED`.
