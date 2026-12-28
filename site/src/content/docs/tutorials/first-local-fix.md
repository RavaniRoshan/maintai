---
title: "Quickstart: First Verified Local Fix"
description: Build the static Maintainer binary, register a repository read-only, and produce an independently verified V3 local patch bundle completely offline.
---

This tutorial walks through a complete disconnected repair (`init -> validate -> plan -> apply -> solve`) using only local files and zero external credentials.

## Prerequisites

- Linux `x86_64` (or cross-compiled `linux/arm64`)
- Go `1.27+` (`CGO_ENABLED=0` static binary; SQLite via `modernc.org/sqlite`)
- `bwrap` (bubblewrap) or rootless `podman` / `docker`
- Python `pytest` (if verifying the sample `orders-py` fixture)

:::tip[Ubuntu 24.04 AppArmor user-namespace restriction]
If `bwrap --unshare-net` reports `bwrap: loopback: Failed RTM_NEWADDR: Operation not permitted` on Ubuntu 24.04+, enable unprivileged user namespaces via an AppArmor `bwrap` profile or `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`.
:::

## 1. Build the static binary

```sh
make build
./bin/maintainer version --json
```

Expect JSON output containing `version`, `goVersion`, `os`, and `arch`.

## 2. Configure operator policy outside the repository

Repository configuration (`.maintainer/maintainer.yaml`) is untrusted input. Engine commands, host secrets, allowed write paths, and trusted principals live strictly in the operator-owned home directory (`$MAINTAINER_HOME/installation.yaml`, defaulting under `~/.local/state/maintainer/installation.yaml`).

```yaml
version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "/abs/path/to/worker"]
    sandbox: bwrap
    networkPolicy: deny
    modelDestination: local-only
checks:
  unit-tests:
    argv: ["pytest"]
    workdir: "."
    timeout: 60
    kind: pytest
allowedWritePaths:
  - src/orders
  - tests/orders
protectedPaths:
  - .git
  - .github/workflows
  - .maintainer
maxLimits:
  taskSeconds: 240
  maxAttempts: 2
  maxRevisions: 5
  maxParallel: 1
trustedActors:
  - "local:your-user"
```

## 3. Discover, validate, plan, and apply

None of `init`, `validate`, or `plan` run repository hooks, git filters, submodules, or project scripts.

```sh
./bin/maintainer init --repo /path/to/repo
./bin/maintainer validate --repo /path/to/repo
./bin/maintainer plan --repo /path/to/repo
./bin/maintainer apply --repo /path/to/repo
```

## 4. Run a bounded offline repair

Pass a local issue Markdown file (`--file`) or inline bug summary (`--local`). Adding `--json` emits machine-readable output:

```sh
./bin/maintainer solve --repo /path/to/repo --file tests/testdata/issues/issue-142.md
./bin/maintainer status --repo /path/to/repo
```

When verification succeeds, Maintainer writes an outbox bundle containing:

- `patch.diff` — Clean unified diff restricted to `allowedWritePaths`
- `evidence.json` — Counterfactual verdict (`baseWitness: "expected-failure"`, `candidateWitness: "pass"`, `suiteIntact: true`, `grade: "V3"`, `disposition: "ready"`)
- `report.md` — Human summary of checks run and artifacts produced
- Redacted execution logs (`maintainer logs <task-id>`)
