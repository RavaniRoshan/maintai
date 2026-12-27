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
| Docker | `/home/shiva/.local/bin/docker` | **Blocked** | Wrapper points to absent `/tmp/opencode/docker-root/usr/bin/docker`; no Docker daemon running. |
| ARM64 Cross-Build | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build` | **Binary Built; Runtime Unrun** | Static `ELF 64-bit ARM aarch64` binary builds cleanly (`bin/maintainer-linux-arm64`); no ARM64 host/QEMU runtime available on this machine. |
| Codex CLI | `codex-cli 0.180.0` (`/home/shiva/.local/bin/codex`) | **Binary & CLI Verified; Live Turn Unrun** | `codex exec --help` confirms `--json`, `--ephemeral`, `--sandbox {read-only,workspace-write,danger-full-access}`, `-C`, `--oss`, `--local-provider`, `--ignore-user-config`, `--ignore-rules`, stdin `-` prompt. Live API turn withheld to avoid unapproved external paid inference. |
| Local Inference (`ollama`) | `http://127.0.0.1:11434/api/tags` | **Daemon Reachable; Zero Models** | Local `ollama serve` daemon is running (`{"models":[]}`), so no local model weights are pre-pulled for live turn throughput benchmarks. |

## Qualification Implications
1. Primary verifiable local sandbox on this workstation today is `bwrap` (`--unshare-net`), while `podman` and `docker` drivers remain supported in `internal/workspace` whenever an OCI image and daemon are configured.
2. Codex CLI (`0.180.0`) adapter translation is validated against documented flags (`codex exec --json --ephemeral --sandbox ... -`) and a structured event stream harness, while full end-to-end offline execution uses the protocol v1 `ExecutableAdapter` against `tests/testdata/adapters/fixture-agent.py` until a local model server or authorized Codex API session is explicitly enabled.
