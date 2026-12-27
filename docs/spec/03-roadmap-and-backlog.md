# Maintainer Agents • Roadmap and backlog

[Previous](02-technical-design.md) · [Index](README.md) · [Next — Acceptance tests and release](04-acceptance-and-release.md)

Proposed release criteria • Decision draft 0.1 • 27 December 2026 • Baseline backlog and adaptive-routing extension

- [29. Solo-founder roadmap](#29-solo-founder-roadmap)
- [30. First build queue](#30-first-build-queue)
- [31. Alpha and release queue](#31-alpha-and-release-queue)
- [Adaptive routing delivery](#adaptive-routing-delivery)

## 29. Solo-founder roadmap

> First prove that an independent reviewer can reproduce a fix and understand the evidence. Add unattended operation only once the checks are credible.

All ranges are cumulative planning targets from kickoff for one founder working with coding agents. Time availability, repository access, hardware, provider terms and current engine behavior are unconfirmed. Advance on evidence. Reforecast after the first adapter and verification experiments.

| Stage | Target | Exit evidence |
| --- | --- | --- |
| M0 · Feasibility | Days 1-3 | Pick a real pilot issue with owner permission. Freeze its base and expected result. Run a direct-agent comparison. Check engine execution, Docker isolation and offline route feasibility. |
| M1 · Vertical proof | Weeks 2-4 | `init` and `solve 142` deliver one real authorized PR in a pilot repo, V3 evidence, durable history and cleanup. An inconclusive case creates only a draft or report. |
| M2 · Developer alpha | Weeks 6-10 | Idempotent apply, trusted events, schedules, revision handling, recovery, resource controls, portable knowledge and bounded single-host concurrency. |
| M3 · Open-source MVP | Months 3-6 | Complete local-only proof, verified packaging and adapters, full acceptance matrix, direct-agent comparison and policy review. Publish the support matrix and negative results. The routing extension adds the B19–B22 Phase 1 gate. |

### Protect the critical path

Do not delay the first repair for multi-agent planning, a new model engine or a GUI. If the first adapter cannot meet offline requirements, qualify a local executable in parallel with the connected product path. Keep disconnected execution mandatory for the MVP gate.

### Decision rule

Halt privileged pilots on unauthorized writes, credential exposure, false evidence or offline egress. If time slips, reduce the advertised stack matrix and move optional UX work. Keep grants, evidence, cleanup and budget enforcement. Avoid a universal compatibility claim.

## 30. First build queue

Each item has a single observable outcome. Keep model-generated changes small enough to inspect in one sitting. The founder approves changes affecting authority, credentials, publication, persistent schema and dependency trust.

| Item | Depends on | Done when | Status | Evidence |
| --- | --- | --- | --- | --- |
| B01 · Pilot fixture | None | One consented issue, frozen base, external oracle, allowed diff and direct-agent time log exist. Keep the known fix out of agent context. | Proposed | — |
| B02 · Profile probes | B01 | Connected engine, local executable, image, Git and provider capabilities have a written pass or blocker. Record exact versions. | Proposed | — |
| B03 · Contracts | B01 | Valid samples parse. Unknown keys, stale trust and unsafe paths fail. A static fixture defines the expected output. | Proposed | — |
| B04 · Local state | B03 | Bootstrap database, store plans, tasks and audit IDs, migrate and reopen a checkpoint. | Proposed | — |
| B05 · Discovery | B03, B04 | Read-only init produces a deterministic capability report and an exportable declaration on two fixtures. | Proposed | — |
| B06 · Isolated worker | B02, B04 | A disposable sandbox produces a bounded diff. Denied paths, credential access and cleanup are tested. | Proposed | — |
| B07 · Grant and intake | B04, B05 | A trusted solve pins one local task or GitHub issue. Duplicate assignment reuses the canonical task. | Proposed | — |
| B08 · Adapter | B06, B07 | Capture a real Codex run as normalized events. Reject malformed results. Store the workspace diff independently. | Proposed | — |
| B09 · Verifier | B06, B01 | Replay the fixed witness on both trees, compare inventories and reject a weakened assertion. | Proposed | — |
| B10 · Delivery | B07-B09 | One PR or local bundle with linked evidence. A simulated timeout after creation causes no duplicate. | Proposed | — |

### First demo script

Run `maintainer init` on the approved checkout. Inspect `maintainer plan`. Invoke `maintainer solve 142` explicitly. Inspect the failing and passing witness and actual PR, stop the process, reopen the task history and confirm no remaining task container. Record operator minutes and any manual intervention.

## 31. Alpha and release queue

| Item | Depends on | Done when | Status | Evidence |
| --- | --- | --- | --- | --- |
| B11 · Service | B10 | Daemon, apply and local socket share one writer. Repeat apply and restart produce one registration. | Proposed | — |
| B12 · Intake | B11 | Automatic triage, verified label authorization, schedules and bounded catch-up work. No automatic backlog sweep. | Proposed | — |
| B13 · Review | B10, B12 | An authorized change request revises the same PR. Scope expansion pauses. Closure releases its resources. | Proposed | — |
| B14 · Coordination | B11 | Lease fencing, path overlap, budget reservation and emergency stop survive race and crash tests. | Proposed | — |
| B15 · Context | B04, B08 | Two agents exchange scoped observations. A new clone reads approved knowledge. Changed skills lose execution trust. | Proposed | — |
| B16 · Portability | B08, B15 | Generic executable runs the protocol, including limits and cancellation. A task resumes from a validated checkpoint on a second engine. | Proposed | — |
| B17 · Offline kit | B02, B11, B16 | Disconnected repair succeeds from preloaded artifacts. Endpoint loss cannot trigger a hosted retry. | Proposed | — |
| B18 · Release | B12-B17 | Complete pilot, record unresolved defects, restore a backup, review license and packaging, publish tested platforms and an operator guide. | Proposed | — |

## Adaptive routing delivery

Keep B01–B18 as the baseline. Build Phase 1 on the existing isolation, restart, local
inference and verification paths. Run baseline pilot and hardware work in parallel
where authorized. M3 release qualification adds T25–T39 for the routing extension.

| Item | Phase / priority | Depends on | Done when | Status |
| --- | --- | --- | --- | --- |
| B19 · Registry and compatible provider boundary | 1 / P0 | B03, B06, B08, B17 | Legacy bindings run unchanged. Validate the optional file, declare capability overrides, and qualify one local and one authorized hosted route with enforced engine controls. T25, T33, T38. | Local adapter implemented. Hosted qualification open |
| B20 · Policy, planning and route explanation | 1 / P0 | B05, B07, B19 | Resolve ordered policies, honor pins and revocations, expose deterministic plan/explain output and deny unauthorized transfers before any inference. T28, T34, T39. | Implemented. Full matrix open |
| B21 · Attempt admission and audit ledger | 1 / P0 | B04, B14, B19 | Reserve cumulative and shared budgets atomically, settle once, retain uncertain exposure and link redacted usage to task and evidence. T31, T32, T37. | Implemented. Full matrix open |
| B22 · Escalation and checkpoint handoff | 1 / P0 | B09, B16, B20, B21 | Retry, switch or fall back under typed triggers, approval and durable limits. Resume from permitted artifacts, retain verification and terminate loops. T26–T30, T35–T38. | Implemented for local fixture. Full matrix open |
| B23 · Provider and operator expansion | 2 / P1 | B22 | Add qualified adapters, conditional routes, active health and fallback chains, hardware-aware admission, benchmark fixtures, calendar and lifecycle limits, and aggregate resource/cost reports. Verify deterministic degraded behavior in outage and saturation drills. | Partial |
| B24 · Performance-based routing | 3 / P2 | B23, B15 | Compare routes with scoped verified outcomes and human effort. Show recommendations with provenance, require approval for policy changes, and test bounded repository optimization before multi-agent or fleet coordination. | Partial |

Defer provider breadth, GPU scheduling, interactive registry management and learned
ranking. A persisted checkpoint, enforceable broker, deterministic policy, independent
verification and bounded admission are prerequisites for automatic switching.

### Founder and coding-agent working agreement

**Always.** Assign one item with fixture, scope, acceptance test and stopping condition. Use a separate worktree. Inspect the diff and test evidence before integrating. Use small, explicit Go interfaces, typed errors, context cancellation and standard formatting.

**Escalate.** Obtain owner review before changing persistence migrations, dependencies, CI, deployment privileges or the allowed external destinations. Keep fixture credentials and real customer data out of prompts and repository history.

**Never.** Disable checks to obtain a pass, mix product implementation and test weakening, log secrets, publish an unapproved patch or grant agents authority to expand their own scope.

---

[Previous](02-technical-design.md) · [Index](README.md) · [Next — Acceptance tests and release](04-acceptance-and-release.md)
