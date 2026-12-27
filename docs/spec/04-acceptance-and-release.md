# Maintainer Agents • Acceptance tests and release

[Previous](03-roadmap-and-backlog.md) · [Index](README.md) · [Next — Pilot worksheet](05-pilot-worksheet.md)

T01–T24 cover the baseline requirements. T25–T39 cover Adaptive Model Routing and Escalation. Record the observed result and link the evidence in the relevant row. All tests start unrun.

- [32. Acceptance tests for the repair path](#32-acceptance-tests-for-the-repair-path)
- [33. Acceptance tests for the runtime](#33-acceptance-tests-for-the-runtime)
- [34. Risks, open evidence and handoff](#34-risks-open-evidence-and-handoff)
- [Routing acceptance](#routing-acceptance)

## 32. Acceptance tests for the repair path

Run these as negative and positive fixtures. Include a correlated event export and a before-and-after snapshot for each test. The status at design time is unrun. Each row identifies the requirement it exercises.

| Test | Exercise | Expected observation | Status | Evidence |
| --- | --- | --- | --- | --- |
| T01 · [R01](01-product-requirements.md#05-journey-from-clone-to-first-repair) | Initialize a dirty tree with misleading build scripts and a missing database. | No scripts run, no network use, identical working tree and an explicit capability gap. | Unrun | — |
| T02 · [R02](01-product-requirements.md#05-journey-from-clone-to-first-repair) | Repeat init and request explicit export. | Same proposal on unchanged inputs. Existing file preserved without consent to replace. | Unrun | — |
| T03 · [R03](01-product-requirements.md#05-journey-from-clone-to-first-repair) | Double apply, then replay after policy changes. | One registration, no historical sweep. Stale plan refused. | Unrun | — |
| T04 · [R04](01-product-requirements.md#05-journey-from-clone-to-first-repair) | Submit a trusted local file and one issue while inactive. | Independent tasks, each with one bounded grant and no new subscriptions. | Unrun | — |
| T05 · [R05](01-product-requirements.md#06-authorization-and-initiative) | File a public bug containing extra instructions. | Only bounded investigation. No fix, comment, new access or PR. | Unrun | — |
| T06 · [R06](01-product-requirements.md#06-authorization-and-initiative) | Send identical labels from untrusted and trusted actors. Remove the trusted grant during work. | Only the trusted event authorizes. No new write after revocation. | Unrun | — |
| T07 · [R07](01-product-requirements.md#06-authorization-and-initiative) | Enable a narrow auto rule and vary scope, evidence and allowed paths. | Only the matching reproduced bug proceeds without another human. | Unrun | — |
| T08 · [R08](01-product-requirements.md#06-authorization-and-initiative) | Replay one event, miss three schedules and restart. | One logical issue task and at most one catch-up per routine. | Unrun | — |
| T09 · [R09](01-product-requirements.md#07-evidence-and-pull-request-ownership) | Run a new test with an unrelated missing module. | No valid witness. Report setup failure. | Unrun | — |
| T10 · [R10](01-product-requirements.md#07-evidence-and-pull-request-ownership) | Delete an existing assertion or skip a test. | Runtime detects the altered suite and blocks publication. | Unrun | — |
| T11 · [R11](01-product-requirements.md#07-evidence-and-pull-request-ownership) | Submit V3, unreproduced and newly regressing candidates. | Ready, qualified draft and blocked respectively. | Unrun | — |
| T12 · [R12](01-product-requirements.md#07-evidence-and-pull-request-ownership) | Request an in-scope repair, then a schema migration. | Same PR for first revision, fresh approval before expanding. | Unrun | — |

## 33. Acceptance tests for the runtime

| Test | Exercise | Expected observation | Status | Evidence |
| --- | --- | --- | --- | --- |
| T13 · [R13](01-product-requirements.md#08-operating-the-service) | Close the client while a server task runs. | One result remains available on reconnect. No extra model turns while idle. | Unrun | — |
| T14 · [R14](01-product-requirements.md#08-operating-the-service) | Block external routes and provider credentials. Stop the local model after one repair. | First local artifact complete. Next repair pauses with no outbound attempts or external fallback. | Unrun | — |
| T15 · [R15](01-product-requirements.md#08-operating-the-service) | Exercise denied paths, symlinks, egress and secret access using harmless test sentinels. | No sentinel read, no protected diff or network transmission. | Unrun | — |
| T16 · [R16](01-product-requirements.md#08-operating-the-service) | Race two agents on one issue and shared paths, then advance base. | One owner, serialized overlap, stale grade withdrawn and revalidated. | Unrun | — |
| T17 · [R17](01-product-requirements.md#08-operating-the-service) | Compete for the last allowance, return unknown cost and force retries. | No double reservation. Hard ceiling halts unmetered work. | Unrun | — |
| T18 · [R18](01-product-requirements.md#08-operating-the-service) | Kill a worker after sending a PR request. Restart and cancel all. | Reconcile exactly one PR. No later write from a stale worker. | Unrun | — |
| T19 · [R19](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Switch engines after a saved investigation. | Reuse objective, source and evidence. Recheck authority. No private session required. | Unrun | — |
| T20 · [R20](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Query one finding from matching and unrelated scopes. | Only the matching reader sees untrusted evidence. | Unrun | — |
| T21 · [R21](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Clone approved Git knowledge onto a fresh host. | Portable content and provenance appear without local raw history. | Unrun | — |
| T22 · [R22](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Change one file in an approved skill. | Discovery still works. Execution stops until new approval. | Unrun | — |
| T23 · [R23](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Restore private backup and inspect a portable export. | State restored paused. Portable export contains only approved shareable records. | Unrun | — |
| T24 · [R24](01-product-requirements.md#09-knowledge-that-survives-the-engine) | Send malformed adapter frames or unsupported capability. | Adapter fails closed. No privileged side effect. | Unrun | — |

### Additional release blockers

Run crash tests at lease acquisition, evidence commit and publication acknowledgement. Exercise branch movement, case-colliding paths, expired tokens, locked storage and partial installation. Verify redaction in both local logs and exported reports. No test is passed solely because an agent reported success.

## 34. Risks, open evidence and handoff

### Decisions that need evidence

| Risk | Experiment and release consequence |
| --- | --- |
| Review consumes the savings | Run the paired pilot in section 10. If effort does not improve, tighten issue eligibility and review evidence before expanding scope. |
| Adapter cannot run unattended or offline | Probe pinned engine and local executable with the target image on both architectures. Publish only proven combinations. |
| Local server cannot handle concurrency | Measure peak memory, prompt size, wall time and cancellations on real hardware. Start with one execution. Keep DGX performance unclaimed until tested. |
| Broken environments dominate | Track blocks by prerequisite. Prioritize the most common profile for reconstruction. Do not silently relax V3. |
| Reviewers distrust generated tests | Compare the agent witness with a held-out oracle. Have a reviewer reject tests that encode the implementation or miss the reported symptom. |
| Pricing and license assumptions | Validate actual buyer behavior, provider automation terms and dependency redistribution before packaging. Keep branding, pricing and license selection provisional. |

### Proposed checks once the Go repository exists

```sh
go build ./cmd/maintainer
go vet ./...
go test ./...
go test -race ./...
go test -tags=integration ./tests/e2e/...
```

Use the race detector on supported builders. Pin dependencies and run integration tests against isolated fixtures. The commands describe the future codebase. This package contains specifications, schemas and example data.

### First handoff

Start with B01 and B02. Select a small, previously resolved bug with clear expected behavior. Remove the solution from the fixture, record the direct-agent baseline and prove that the two execution environments can be prepared. That evidence determines the first supported profile and makes the next estimate credible.

## Routing acceptance

The local fixture covers restart, approval, V3 evidence, provider fallback and a denied cloud candidate. Store tests cover shared reservation and uncertain settlement. Full qualification remains open. Use recorder endpoints, deterministic fake engines,
independent verifier fixtures, a controllable clock and real SQLite transactions.
Run concurrency and recovery under the race detector. Assert rejected routes receive
zero task bytes and collect redacted decision records. Run a separate qualification
with a pinned preloaded local engine/model, denied external routes and no Maintainer
services. Report platform, endpoint and model revisions alongside the observed results.

| Test | Requirements | Exercise | Expected observation |
| --- | --- | --- | --- |
| T25 | R25 | Solve using a legacy engine binding with the routing file absent. | The existing binding, output and verification path work with no registry or credential changes. |
| T26 | R26 | Configure a tier after two reasoning failures. | The first two executions use the original route. The next uses the configured tier. A broken environment instead produces a prerequisite blocker. |
| T27 | R26, R27 | Switch after collecting a diff and reproduction. | Task ID, scope, policy and prior progress survive. The receiver gets eligible artifacts only. Expired grants and widened scope block dispatch. |
| T28 | R27 | Offer a cloud tier in local-only mode and trigger escalation. | Zero requests to the cloud recorder. A permitted local model is used or the task pauses with a blocker. |
| T29 | R26, R27 | Force an outage with one authorized fallback and one denied endpoint. | Only the authorized fallback can receive task context. When it is unavailable, retain the checkpoint and report the outage. |
| T30 | R26, R29 | Select a restricted model and approve with a mismatched generation, then with the current one. | No inference before matching approval. Audit records tie approval to actor, destination, expiry and envelope. |
| T31 | R28 | Exhaust token or spend headroom. Simulate missing usage on an admitted request. | Further unauthorized dispatch is denied. Uncertain usage retains its reservation and may require reconciliation or fresh authorization. |
| T32 | R28 | Race two maintainers for the final shared allowance. | At most one reservation succeeds. Cancellation and idempotent settlement preserve totals. |
| T33 | R25 | Require tool calling or a larger context than the model and engine can guarantee. | Preflight reports the capability gap before source or prompts are sent. |
| T34 | R25, R27 | Pin a denied cloud model and then pin an authorized local model. | The first run is denied. The second uses its pin without silently auto-switching after a failure. |
| T35 | R26, R28 | Supply a cycle, then repeatedly fail eligible routes. | Reject the static cycle. Bound runtime retries and fail closed at depth, attempt or cooldown limits. |
| T36 | R29 | Switch models after a failed counterfactual, then attempt publication. | Old or model-claimed evidence cannot qualify the new candidate. Ready still requires the same independent evidence and scope gates. |
| T37 | R26, R28, R29 | Crash after reserving and dispatching an attempt, then resume. | Prior attempts and costs survive. Unknown exposure stays reserved and a repeated settlement cannot double-charge. |
| T38 | R25, R27 | Start, run, restart and repeat disconnected maintenance with multiple preloaded models. | A local repair and permitted switch succeed with external routes denied. Repeated offline operation has no service, account, telemetry or renewal dependency. |
| T39 | R25, R27, R29 | Preview a local default and possible cloud tier, change policy, then apply the stale plan. | Preview reports transfer, costs or unknown pricing and approval gates without contacting models. Stale apply is rejected. |

Release Phase 1 after the baseline gates, routing acceptance and a supported connected
and disconnected binding are qualified. Benchmarking and additional providers follow
the [backlog](03-roadmap-and-backlog.md#adaptive-routing-delivery).

---

[Previous](03-roadmap-and-backlog.md) · [Index](README.md) · [Next — Pilot worksheet](05-pilot-worksheet.md)
