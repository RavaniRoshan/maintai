# Maintainer Agents — Operating Guide

## Supported Host Matrix (Verified in Local Environment)

| Component | Tested Version / Target | Status | Notes |
| --- | --- | --- | --- |
| OS / Arch | Linux `x86_64` (`linux/amd64`) / `linux/arm64` build | **Tested (`amd64`), Cross-Built (`arm64`)** | `bwrap 0.9.0` & rootless `podman 4.9.3` `--network=none` verified on `amd64`. Static `linux/arm64` builds cleanly (`make build-arm64`), untested on ARM64 hardware. |
| Go Toolchain | Go `1.27.2` (pure-Go SQLite via `modernc.org/sqlite`) | **Tested** | Builds static/CGo-free `./bin/maintainer` & `./bin/maintainer-linux-arm64` and runs `go test -json` verification. |
| Python Runner | Python `3.12.3` + `pytest 9.0.3` (`--junitxml`) | **Tested** | Counterfactual `B` / `B+T` / `B+P+T` witness + tamper/setup detection verified. |
| Node Runner | Node `v24.21.0` (`node --test --test-reporter=tap`) | **Tested** | Counterfactual `B` / `B+T` / `B+P+T` witness verified on `calc-node`. |
| OCI Containers | `podman 4.9.3` (rootless), `docker` | **Podman Tested; Docker Builder Ready** | Rootless Podman (`--userns=keep-id --cap-drop=ALL --read-only --network=none`) verified offline (`TestPodmanRootlessSandboxOffline`); `Containerfile` included; host lacks Docker daemon. |
| Codex CLI | `codex-cli 0.180.0` | **CLI/Stream Tested; Live API Unrun** | Command flags and JSONL normalization verified; live paid turns withheld in offline test runs. |
| GitHub API | REST v3 (`HTTPGitHubClient`) + `PublishGuardedPR` | **HTTP Mock Tested; Live Unrun** | Tested via `httptest.Server` and timeout reconciliation doubles; live GitHub App runs require explicit operator credentials. |

---

## Quick Start (Local Disconnected Mode)

1. **Build binary:**
   ```sh
   make build
   ```
2. **Create operator-owned `installation.yaml` outside the repo checkout (`~/.local/state/maintainer/installation.yaml` or `$MAINTAINER_HOME/installation.yaml`):**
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
       timeout: 120
       kind: pytest
   allowedWritePaths:
     - src/orders
     - tests/orders
   protectedPaths:
     - .git
     - .github/workflows
     - .maintainer
   maxLimits:
     taskSeconds: 900
     maxAttempts: 3
     maxRevisions: 5
     maxParallel: 1
   trustedActors:
     - "local:your-user"
   ```
3. **Initialize & inspect (read-only):**
   ```sh
   ./bin/maintainer init --repo /path/to/repo
   ./bin/maintainer validate --repo /path/to/repo
   ./bin/maintainer plan --repo /path/to/repo
   ./bin/maintainer apply --repo /path/to/repo
   ```
4. **Assign a bounded repair:**
   ```sh
   ./bin/maintainer solve --repo /path/to/repo --file issue.md
   ./bin/maintainer status --repo /path/to/repo
   ./bin/maintainer logs <task-id>
   ```

---

## CLI Command Reference

- `maintainer [--json] init [--repo PATH] [--export PATH] [--force]`
- `maintainer [--json] validate [--repo PATH] [--file PATH]`
- `maintainer [--json] plan [--repo PATH]`
- `maintainer [--json] apply [--repo PATH] [--plan ID]`
- `maintainer [--json] solve [--repo PATH] [--agent NAME] [--file PATH | --local TEXT] [--out DIR] [--async]`
- `maintainer [--json] daemon start [--foreground=true|false] | stop | health`
- `maintainer [--json] pause --all [--reason TEXT]`
- `maintainer [--json] cancel --all`
- `maintainer [--json] resume [--all | <task-id>] [--repo PATH] [--engine NAME]`
- `maintainer [--json] status [--repo PATH]`
- `maintainer [--json] logs <task-id>`
- `maintainer [--json] memory list|export|approve-skill [...]`
- `maintainer [--json] backup create --out DIR | restore --from DIR --home NEW_HOME`
- `maintainer [--json] bundle export --out DIR | verify --from DIR`

Exit codes: `0` success, `2` invalid input/config, `3` missing capability, `4` authorization denied, `5` resource limit, `6` blocked/verification failure, `7` external state uncertain.

---

## Backup, Restore & Offline Kit

### Consistent Backup & Paused Restore
```sh
./bin/maintainer backup create --out /var/backups/maintainer-2026-12-27
./bin/maintainer backup restore --from /var/backups/maintainer-2026-12-27 --home /var/lib/maintainer-restored
```
Restores run `PRAGMA integrity_check`, verify SHA-256 checksums for SQLite and private artifacts, clear abandoned leases/path locks, mark in-flight executions `lost`, and force `pausedAll = true` until an operator verifies external state and runs `maintainer resume --all`.

### Offline Bundle Export & Verification
```sh
./bin/maintainer bundle export --out /opt/maintainer-kit
./bin/maintainer bundle verify --from /opt/maintainer-kit
```
Verifies embedded Draft 2020-12 contract schemas, offline templates, license inventory, and `SHA256SUMS` completely offline.
