<p align="center">
  <img src="./assets/readme/hero.svg" width="100%"
       alt="Maintainer Agents — Open-source, local-first runtime for turning authorized bug reports into independently verified pull requests or offline patches.">
</p>

<p align="center">
  <a href="https://ravaniroshan.github.io/maintai/"><strong>Documentation Site</strong></a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#verified-runtime-matrix">Runtime Matrix</a> ·
  <a href="docs/spec/README.md">Specifications</a> ·
  <a href="docs/OPERATING-GUIDE.md">Operating Guide</a>
</p>

---

**Maintainer Agents** is an open-source, self-hostable runtime written in Go that turns authorized bug reports into independently verified pull requests or local patch bundles. It runs as a single static binary with embedded SQLite (`modernc.org/sqlite`), supports fully offline execution with local inference, and enforces filesystem, credential, and test-integrity boundaries outside model prompts.

> [!IMPORTANT]
> Coding engines never grade their own work. A bug-fix candidate only reaches review-ready (`V3`) when an independent verifier proves that the extracted regression test **fails** on the base commit and **passes** alongside the fix with all baseline checks intact.

---

## Why Maintainer Agents Exists

Autonomous coding agents typically run with host shell credentials, direct network access, and the ability to mark their own changes complete. Maintainer Agents separates untrusted reasoning from repository admission, isolation, verification, and publication:

| Concern | Enforced Runtime Guarantee | Where It Lives |
| --- | --- | --- |
| **Untrusted Inputs** | `init`, `validate`, and `plan` never run repository hooks, git filters, submodules, or project scripts | [`internal/inventory`](internal/inventory), [`internal/policy`](internal/policy) |
| **Boundary Enforcement** | Runtime enforces `writePaths` allowlists, path locks, and protected paths (`.git`, `.github/workflows`, `.maintainer`) in Go | [`internal/workspace`](internal/workspace), [`internal/state`](internal/state) |
| **Zero Secret Exposure** | Agent containers/sandboxes receive zero GitHub tokens or host home credentials; secrets are redacted from all artifacts and logs | [`internal/core`](internal/core), [`internal/engines`](internal/engines) |
| **Hostile Verification** | Counterfactual verification replays cleanly against `B`, `B+T`, and `B+P+T` under `--network=none` | [`internal/evidence`](internal/evidence) |
| **Guarded Delivery** | Connected PRs commit verified trees onto owned task branches via `--force-with-lease` under an expected remote head | [`internal/delivery`](internal/delivery), [`internal/sources`](internal/sources) |

---

## How It Works

<p align="center">
  <img src="./assets/readme/workflow.svg" width="100%"
       alt="Four-stage Maintainer Agents security pipeline: Intake and Policy, Isolated Sandbox Engine, Hostile Counterfactual Verifier (B+T fails, B+P+T passes under network=none), and Guarded Delivery Outbox.">
</p>

1. **Intake & Policy Lock:** Public issue webhooks or pollers are treated as untrusted text; only trusted actors or trusted labels (e.g. `maintainer:fix`) mint scoped implementation grants bounded by time, cost, attempts, and allowed `writePaths`.
2. **Isolated Sandbox Execution:** The selected coding engine (Adapter v1 executable, `codex-cli`, or OpenAI-compatible routed model) runs inside an ephemeral detached worktree isolated with `bwrap`, rootless `podman`, or `docker`.
3. **Independent Counterfactual Grading (`V0`–`V4`):**
   - Splits candidate changes into implementation diff (`P`) and regression witness test (`T`).
   - Verifies baseline (`B`), confirms `B + T` reproduces the reported bug (`expected-failure`), and verifies `B + P + T` passes with zero new failures and baseline inventory intact (`suiteIntact: true` -> `V3`).
4. **Outbox-First Delivery:** Emits a deterministic local bundle (`patch.diff`, `evidence.json`, `report.md`, redacted logs) or publishes a guarded pull request authenticated via scoped GitHub App installation tokens.

---

<a id="quick-start"></a>
## Quick Start

### 1. Build the Static Binary

Requires Go `1.27+` (`CGO_ENABLED=0`; zero external database dependencies) and `bwrap` (or rootless `podman` / `docker`) on Linux:

```sh
make build            # builds static ./bin/maintainer (linux/amd64)
make build-arm64      # optional: builds ./bin/maintainer-linux-arm64
./bin/maintainer version --json
```

### 2. Bind a Local Engine Outside the Repository

Create an operator-owned config at `~/.local/state/maintainer/installation.yaml` (never inside the target repo). An example local Ollama Adapter v1 worker ships at [`examples/adapters/ollama-worker.py`](examples/adapters/ollama-worker.py):

```yaml
version: 1
engines:
  local-worker:
    adapterType: executable
    command: ["python3", "/abs/path/to/examples/adapters/ollama-worker.py"]
    sandbox: bwrap
    networkPolicy: allow-broker
    modelDestination: local-only
    endpointURL: "http://127.0.0.1:11434/api/tags"
    env:
      OLLAMA_HOST: "http://127.0.0.1:11434"
      OLLAMA_MODEL: "qwen2.5-coder:3b"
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

### 3. Discover, Plan, Apply, and Solve

```sh
./bin/maintainer init --repo /path/to/repo       # read-only discovery & manifest proposal
./bin/maintainer validate --repo /path/to/repo   # Draft 2020-12 schema + policy check
./bin/maintainer plan --repo /path/to/repo       # deterministic plan preview
./bin/maintainer apply --repo /path/to/repo      # commit validated plan to local SQLite state
./bin/maintainer solve --repo /path/to/repo --file tests/testdata/issues/issue-142.md
./bin/maintainer status --repo /path/to/repo     # inspect verification grade & evidence
```

> [!TIP]
> Add `--json` before any subcommand for machine-readable scripting, or export a reproducible air-gapped kit with `maintainer bundle export --out /opt/maintainer-kit`.

---

## Core CLI & Operations

| Area | Commands | Purpose |
| --- | --- | --- |
| **Lifecycle** | `init`, `validate`, `plan`, `apply`, `solve`, `review` | Discover repo profiles, plan changes, run bounded solves, refresh PR checks |
| **Daemon & Safety** | `daemon start\|stop\|health`, `pause --all`, `cancel --all`, `resume` | Owner-only Unix socket daemon (`SO_PEERCRED`), global emergency pause, revision resume |
| **Models & Routing** | `models list\|status\|test\|benchmark`, `routing validate\|explain\|reconcile\|performance` | Optional multi-model fallback, approval gates, and budget reconciliation |
| **Memory & Ops** | `memory list\|export\|approve-skill`, `backup create\|restore`, `bundle export\|verify`, `status`, `logs` | Scoped observations, skill hash trust, paused state restore, offline kit verification |

Exit codes follow deterministic scripting contracts: `0` success, `2` invalid input, `3` missing capability, `4` authorization denied, `5` resource limit, `6` verification blocked, `7` external state uncertain.

---

<a id="verified-runtime-matrix"></a>
## Verified Runtime Matrix & Honest Boundaries

| Component | Verified Target | Status |
| --- | --- | --- |
| **Linux Sandboxes** | `bwrap 0.9.0`, rootless `podman 4.9.3`, `Docker Desktop 29.9.3` | **Verified** (`V3` counterfactual execution under `--network=none` and [`Containerfile`](Containerfile) `--cap-drop=ALL --read-only`) |
| **Language Profiles** | Python (`pytest --junitxml`), Go (`go test -json`), Node (`node --test --test-reporter=tap`) | **Verified** (`B` / `B+T` / `B+P+T` counterfactual suites + setup/tamper detection) |
| **Local Inference** | `ollama 0.31.1` (`qwen2.5-coder:3b`) & `codex-cli 0.180.0` in `bwrap` | **Verified** (unassisted `orders-py` `V3` + held-out B01 oracle, routed loopback proxy fallback, Codex `--oss` turn) |
| **GitHub Integration** | `RavaniRoshan/maintai-sandbox-orders` via scoped GitHub App | **Verified Live** (RS256 JWT installation tokens, issue polling, guarded `--force-with-lease` PR creation, review refresh & cleanup) |
| **Acceptance Suites** | `T01`–`T24` baseline, `T25`–`T39` routing, §34 crash/redaction drills | **Automated `-race` Pass** across all 15 Go packages and E2E integration suites |

**Known open validations requiring external hardware/credentials:**
- Paid hosted API qualification (`MAINTAINER_TEST_HOSTED=1`) and `7B+` Codex OSS autonomous file-editing turns.
- Physical `linux/arm64` execution of the cross-compiled `bin/maintainer-linux-arm64` binary.
- Hardware-enforced GPU quota backends and the 25-case human pilot worksheet ([`docs/spec/05-pilot-worksheet.md`](docs/spec/05-pilot-worksheet.md)).

---

## Documentation & Development

- **Documentation Website (GitHub Pages):** [`ravaniroshan.github.io/maintai`](https://ravaniroshan.github.io/maintai/) (source built with Astro Starlight in [`site/`](site/))
- **Operator Reference:** [`docs/OPERATING-GUIDE.md`](docs/OPERATING-GUIDE.md) · [`docs/PROJECT-STATUS.md`](docs/PROJECT-STATUS.md) · [`docs/DECISIONS.md`](docs/DECISIONS.md)
- **Specifications & Contracts:** [`docs/spec/README.md`](docs/spec/README.md) · [`contracts/`](contracts/) (`event`, `evidence`, `maintainer`, `model-routing`, `request`)
- **Contributor Architecture Rules:** [`AGENTS.md`](AGENTS.md)

```sh
make vet            # Run go vet ./...
make staticcheck    # Run staticcheck ./...
make validate-spec  # Validate Draft 2020-12 schemas and spec fixtures
make test-race      # Run Go race detector unit suite
make release-check  # Full build + arm64 + vet + staticcheck + test-race + e2e + spec validation
```

Licensed under [`LICENSE`](LICENSE) (Apache-2.0); third-party dependency inventory in [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).
