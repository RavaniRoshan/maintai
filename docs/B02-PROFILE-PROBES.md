# B02 · Environment & Profile Probes

**Date:** 2026-12-27  
**Host Architecture:** `Linux 6.18.58.1-microsoft-standard-WSL2 x86_64` (`linux/amd64`)

## Verified Components & Versions

| Component | Detected Binary / Version | Probe Result | Notes / Blockers |
| --- | --- | --- | --- |
| Go toolchain | `go version go1.27.2 linux/amd64` (`/home/linuxbrew/.linuxbrew/bin/go`) | **Pass** | Pure-Go compilation (`modernc.org/sqlite`) works cleanly. |
| Static analysis | `staticcheck 2026.2.2 (0.8.2)` (`/home/shiva/go/bin/staticcheck`) | **Pass** | Available for CI/dev checks. |
| Git | `git version 2.43.0` (`/usr/bin/git`) | **Pass** | Supports `git worktree`, `-c core.hooksPath=/dev/null`, `-c credential.helper=`. |
| Python + pytest | `Python 3.12.3`, `pytest 9.0.3` (`/home/shiva/.local/bin/pytest`) | **Pass** | Supports `--junitxml` structured inventory reporting for B09. |
| Bubblewrap (`bwrap`) | `bubblewrap 0.9.0` (`/usr/bin/bwrap`) | **Pass** | Verified `--ro-bind / / --dev /dev --proc /proc --unshare-net true` succeeds unprivileged. |
| Podman | `podman version 4.9.3` (`/usr/bin/podman`, rootless `overlay`) | **Pass (Full V3 E2E Verified)** | Verified rootless `podman run --rm --userns=keep-id --cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none` across containerized `maintainer --version --json`, in-container `ExecutableAdapter.Probe`, `Execute`, and `B`/`B+T`/`B+P+T` counterfactual V3 verification (`TestPodmanFullMaintenanceCycleV3AndContainerizedCLI`, `TestPodmanRootlessSandboxOffline`). |
| Docker | `/usr/bin/docker` (`Docker version 29.9.3`, `/var/run/docker.sock`) | **Pass (Containerfile + Full V3 E2E Verified)** | `ResolveContainerBinary("docker")` bypasses dead `/home/shiva/.local/bin/docker` and `~/bin/docker` shims cleanly. Built `Containerfile`, verified hardened `--cap-drop=ALL --security-opt=no-new-privileges --read-only --network=none` CLI (`--version --json`, `bundle export`/`verify`, `init`, `validate`, `plan`), and passed `TestContainerFullMaintenanceCycleV3AndCLI/docker` (`9.75s`). |
| ARM64 Cross-Build | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build` | **Binary Built; Runtime Unrun** | Static `ELF 64-bit ARM aarch64` binary builds cleanly (`bin/maintainer-linux-arm64`); no ARM64 host/QEMU runtime available on this machine. |
| Codex CLI | `codex-cli 0.180.0` (`/home/shiva/.local/bin/codex`) | **Pass (`Probe` + Warm `--oss` Turn in `bwrap`)** | Passed `CodexAdapter.Probe` and `CodexAdapter.Execute` inside `bwrap` (`ExtraROPathsForCommand` symlink resolution + `-c approval_policy="never"`, `networkPolicy: allow-broker`) against local Ollama `qwen2.5-coder:3b` (`2.71s` warm, `1054` in / `62` out tokens, `0` approval warnings; ~41s cold startup earlier). Codex emits `Model metadata for qwen2.5-coder:3b not found` warning and raw JSON tool blocks in `agent_message` text, so unassisted Codex multi-step editing awaits a larger tool-calling OSS or API model. |
| Local Inference (`ollama`) | `ollama 0.31.1` (`http://127.0.0.1:11434/api/tags`, `qwen2.5-coder:3b` `f72c60cabf62`, 1.9 GB) | **Pass (Live Unassisted + Routed V3 Verified)** | Runs `100% GPU` (2.2–2.4 GiB VRAM on NVIDIA GeForce RTX 3050 Laptop GPU 4 GiB, `-c 4096`). Passed full unassisted `orders-py` `Init -> Apply -> Solve -> V3 Ready` + held-out B01 oracle (`TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle`: `16.2s`, `911` in / `698` out tokens) via `examples/adapters/ollama-worker.py`, and passed routed fallback `TestLiveRoutedOllamaProxyRepair` (`4.95s`, `250` in / `101` out). |
| GitHub App REST v3 | `maintai-sandbox-438275` (`App ID 6427963`, `Installation 198396311`) | **Pass (Live Sandbox End-to-End Verified)** | Scoped solely to private `RavaniRoshan/maintai-sandbox-orders`. Verified native RS256 JWT + short-lived installation token minting (`internal/sources/app_auth.go`), live issue event polling, `qwen2.5-coder:3b` `V3` repair, `--force-with-lease` HTTPS branch push (`x-access-token`), PR #4 creation, `RefreshReview`, and fresh remote PR clone check against the held-out B01 oracle (`TestLiveGitHubAppSandboxPollSolveBranchPRAndOracle`, `42.83s`). |

## Qualification Implications
1. All three local sandboxes (`bwrap 0.9.0`, rootless `podman 4.9.3`, and `Docker Desktop 29.9.3`) execute isolated builds, agents, and independent `B` / `B+T` / `B+P+T` counterfactual verification on `linux/amd64`.
2. Adapter v1 (`examples/adapters/ollama-worker.py`) and the routed OpenAI-compatible provider deliver verified V3 repairs on local `ollama 0.31.1` + `qwen2.5-coder:3b`; Codex CLI `0.180.0` works cleanly inside `bwrap` for `--oss` turns when given `-c approval_policy="never"` and host symlink mounts.
