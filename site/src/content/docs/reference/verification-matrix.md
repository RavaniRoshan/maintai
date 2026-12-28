---
title: Verified Runtime Matrix & Remaining Boundaries
description: Directly verified toolchains, containers, inference backends, GitHub App workflows, and remaining external validations.
---

Maintainer distinguishes controlled fixture validation, live loopback/sandbox qualification, and remaining external validations that require paid credentials or physical non-x86 hardware.

## Verified platforms & integrations

| Component | Target Tested | Status | Scope Verified |
| --- | --- | --- | --- |
| **Toolchain & Binary** | Go `1.27.2`, pure-Go SQLite (`modernc.org/sqlite`) | **Verified** | Static `linux/amd64` (`make build`) & cross-built `linux/arm64` (`make build-arm64`), `go vet`, `staticcheck`, `go test -count=1 -race ./...` (all 15 packages) |
| **Linux Sandbox (`bwrap`)** | `bwrap 0.9.0` | **Verified** | Namespace/mount/credential isolation, `--unshare-net` counterfactual verifier, host symlink binds for `codex-cli` |
| **Containers (`podman` / `docker`)** | `podman 4.9.3` (rootless), `Docker Desktop 29.9.3` (`x86_64`) | **Verified** | Multi-stage `Containerfile` (`--cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none`) and `TestContainerFullMaintenanceCycleV3AndCLI` (`podman` + `docker`) |
| **Test Runners** | Python `pytest 9.0.3`, Go `go test -json`, Node `node --test` | **Verified** | Counterfactual `B` / `B+T` / `B+P+T`, baseline failure/tamper detection (`T09`, `T10`) |
| **Local Inference** | `ollama 0.31.1` (`qwen2.5-coder:3b`), `codex-cli 0.180.0` | **Verified** | Unassisted `orders-py` `V3` + held-out B01 oracle via `examples/adapters/ollama-worker.py`, loopback proxy fallback (`TestLiveRoutedOllamaProxyRepair`), `codex --oss` inside `bwrap` |
| **GitHub App Live E2E** | `RavaniRoshan/maintai-sandbox-orders` | **Verified** | RS256 App JWT -> installation token minting, issue polling, live `V3` repair, `--force-with-lease` branch push, PR creation/refresh, held-out oracle, cleanup |
| **Acceptance Suites** | `T01`–`T24`, `T25`–`T39`, §34 Release Blockers | **Verified** | `go test -tags=integration -count=1 -race ./tests/e2e/...` |

## Open external validations

1. **Hosted API qualification (`MAINTAINER_TEST_HOSTED=1`):** Requires an authorized paid hosted inference endpoint and credential.
2. **Physical `linux/arm64` hardware test:** `bin/maintainer-linux-arm64` cross-compiles cleanly (`make build-arm64`), awaiting execution on physical ARM64 hardware.
3. **Full autonomous `7B+` Codex OSS edits:** `codex-cli --oss --local-provider ollama` investigation turns pass inside `bwrap`, whereas full multi-step Codex tool-calling file edits await a `7B+` tool-capable model.
4. **External human pilot:** Measuring the 25-case human pilot comparison (`docs/spec/05-pilot-worksheet.md`).
