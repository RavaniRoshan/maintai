# ADR 0002: Layered Sandbox Backends and Counterfactual P/T Verification Split

- **Status:** Accepted
- **Date:** 2026-12-27
- **Deciders:** Solo founder / Principal implementation engineer

## Context
Host environment probes (B02) show:
- `/home/shiva/.local/bin/docker` points to a non-existent `/tmp/opencode/docker-root/usr/bin/docker` path and no Docker daemon is running.
- Rootless `podman` (`4.9.3`, `overlay` graph driver) is installed, with zero preloaded local OCI images.
- `bubblewrap` (`bwrap 0.9.0`) is installed and verified working with `--unshare-net --ro-bind ... --dev /dev --proc /proc`.
- `codex-cli 0.180.0` is installed locally.

Additionally, `Maintainer-Agents/02-technical-design.md` (§19, §21) requires:
1. Disposable worktree + isolated execution with network denial and denied access to host home/checkout `.git`/secrets.
2. Independent counterfactual verification splitting candidate edits into behavior fix `P` and regression test `T`, running `B`, `B+T`, and `B+P+T` in separate fresh environments, and rejecting weakened or deleted baseline tests.

## Decision
1. **Sandbox backend abstraction (`internal/workspace`):** Implement a `SandboxExecutor` supporting `podman`, `docker`, and `bwrap` backends behind a single capability-verified interface.
   - When OCI container images and daemon are configured/available, `podman` or `docker` runs with `--network=none --cap-drop=ALL --security-opt=no-new-privileges --read-only --pids-limit --memory --cpus` and an unprivileged user.
   - On Linux hosts without a container daemon or preloaded image (including CI/workstation validation here), `bwrap` provides real Linux namespace + mount + `--unshare-net` isolation with explicit read-only binds, clean tmpfs scratch, empty synthetic `$HOME`, and process-group timeout termination.
   - If a policy requires an unavailable isolation control (e.g. `sandbox: container` when no container daemon/image is ready, or network isolation when `bwrap --unshare-net` fails), execution fails closed with exit code `3` / `6` rather than silently downgrading to unsandboxed host execution.
2. **Counterfactual `P` vs `T` split (`internal/evidence`):**
   - Classify diff hunks/files against operator-configured test path patterns (e.g. `tests/`, `*_test.py`, `*_test.go`) and inspect hunks of existing test files.
   - Purely new test files or strictly appended test functions in allowed test paths belong to `T`; product edits in `writePaths` belong to `P`.
   - Any deletion or modification of existing test lines/assertions, or introduction of skip markers (`@pytest.mark.skip`, `unittest.skip`, `t.Skip`, `.skip(`) in existing tests immediately sets `suiteIntact = false` and disposition `blocked` (honoring R10 / T10).
   - Parse structured test output (`pytest --junitxml` / `go test -json` / structured profile parsers) so witness failure on `B+T` distinguishes genuine behavioral assertion failures (`expected-failure`) from import/syntax/missing-dependency setup failures (`inconclusive`, honoring R09 / T09).

## Consequences
- Real kernel-enforced isolation tests run deterministically on this host today using `bwrap` and remain ready for `podman`/`docker` containers as soon as an OCI image is loaded.
- The counterfactual verifier catches test tampering, skipped assertions, and setup failures deterministically without trusting agent self-reports.
