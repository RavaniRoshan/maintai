# Maintainer Agents • Product requirements

[Index](README.md) · [Next — Technical design](02-technical-design.md)

Working name • Decision draft 0.1 • 27 December 2026 • Solo founder

- [01. The product decision](#01-the-product-decision)
- [02. Market thesis and substitutes](#02-market-thesis-and-substitutes)
- [03. Users, outcomes and business model](#03-users-outcomes-and-business-model)
- [04. Scope and release boundaries](#04-scope-and-release-boundaries)
- [05. Journey from clone to first repair](#05-journey-from-clone-to-first-repair)
- [06. Authorization and initiative](#06-authorization-and-initiative)
- [07. Evidence and pull request ownership](#07-evidence-and-pull-request-ownership)
- [08. Operating the service](#08-operating-the-service)
- [09. Knowledge that survives the engine](#09-knowledge-that-survives-the-engine)
- [Adaptive Model Routing and Escalation](#adaptive-model-routing-and-escalation)
- [10. Proving value before expanding](#10-proving-value-before-expanding)

## 01. The product decision

> Give a developer one command to understand a repository, then turn an authorized bug report into a small pull request with evidence that the fix works.

A developer has a backlog of real bugs, a coding agent and too little time to supervise each repair. Today they have to recover context, prepare an environment, explain the issue, check the proposed fix and return each time CI or a reviewer responds. Maintainer should take responsibility for that sequence until the pull request closes.

### First customer and first promise

An independent developer or a small engineering team can install the open-source runtime on a machine they control. Within five minutes on a supported, pre-provisioned repository, `maintainer init` should explain what can run and what is missing. The operator explicitly activates ongoing work with `maintainer apply`. A trusted person can also assign a single issue without starting a background service.

### The product in one example

`maintainer solve 142` should produce a reviewable fix, a clearly qualified draft, or a useful blocker report. The developer must be able to see what failed before, what passed afterward, what was skipped, what the work cost and who authorized it. The human decides whether to merge.

### Strategic boundary

Launch as an open-source autonomous maintenance platform. The long-term ambition is an operating system for autonomous engineering teams. Keep agent definitions, authorization and evidence portable so a team can change its models or hosting independently.

| Horizon | Product commitment |
| --- | --- |
| First proof | One real issue, one engine, one reproducible failure, one reviewable PR. |
| Open-source MVP | One-shot and persistent operation, GitHub and disconnected local Git, scoped memory, bounded coordination and PR ownership. |
| Later platform | Multiple specialized agents, shared organizational knowledge, native intelligence, remote workers and managed operations. |

**Status.** The product decisions reflect the discovery session. Commands, configuration, technical controls, targets and time ranges describe a proposed system. No working runtime, benchmark result, hardware certification or customer commitment is implied.

## 02. Market thesis and substitutes

> The opportunity rests on reducing the human work required per accepted fix. Headcount estimates are a poor proxy for that outcome.

### What the evidence supports

In the [Atlassian AI SDLC Index](https://www.atlassian.com/blog/company-news/introducing-the-atlassian-ai-sdlc-index), the October 2026 observation was 57.8% of time on new capabilities across a 214-company self-reported series. The remainder is about 42%. This measures time allocation. It cannot establish how many people hold maintenance roles, how much work is automatable or what teams will pay.

[GetYourGuide's engineering account](https://www.getyourguide.careers/posts/from-backlog-to-autopilot-our-ai-workflow-that-merges-5-000-pull-requests-a-month) describes over 5,000 monthly dependency-update merges across more than 250 repositories. It also describes an agent deleting a failing test. This is evidence of internal investment and a concrete failure mode in one organization. A third-party purchasing decision remains unproven.

### Alternatives a pilot must beat

| Existing option | What it already covers | Our testable reason to switch |
| --- | --- | --- |
| [GitHub Repo Assist](https://github.github.com/gh-aw/gallery/maintaining-repos/) | Recurring maintenance, draft PRs, memory and subsequent repairs. | Can the same policy work on GitHub and in a disconnected lab? |
| [ProPR](https://github.com/integry/propr) | Self-hosted issue-to-PR execution using containers, worktrees and review loops. | Does independent reproduction save reviewers enough time? |
| [Docker Agent](https://docs.docker.com/ai/docker-agent/concepts/distribution/) | Portable agent definitions and distribution through registries. | Can setup produce a usable maintenance workflow with less operator work? |
| [OpsLevel and Tidra](https://www.opslevel.com/resources/maintenance-agent) | Coordinated maintenance campaigns across repositories. | Can one engineer adopt a useful single-repo workflow without a rollout? |
| Direct agent plus scripts | The developer controls the prompt, CI and execution. | Does Maintainer reduce total human effort using the very same model? |

These comparisons describe documented capabilities. The proposed advantages are hypotheses. The most credible failure is that existing tools already solve the job at a lower total cost.

## 03. Users, outcomes and business model

### Who the first version serves

| User | Moment of need | Success looks like |
| --- | --- | --- |
| Independent maintainer | An old issue is still open because the project takes time to reload mentally. | Assign it once and inspect a small patch with a repeatable test. |
| Startup engineering lead | Routine bugs keep interrupting planned work. | Trusted labels authorize work within a budget. Reviewers spend fewer minutes per accepted fix. |
| Local infrastructure owner | A private repository and model must stay on premises. | Complete a repair without external traffic, an account or an online dependency install. |
| Enterprise platform team, later | Teams need consistent policy across many services. | Delegate scope, audit outcomes, manage exceptions and portable knowledge centrally. |

### Why developers might stay

Setup wins the first attempt. Independent verification gives a reviewer a reason to accept a second attempt. Persistent task history and approved Git knowledge reduce the cost of returning months later, even with a different engine. Measure all three effects separately.

### Open-source and commercial boundary

The CLI, daemon, adapters, local memory, self-hosting, portable skills and offline capabilities are intended to remain open source. Apache-2.0 is the candidate, pending a dependency, distribution and licensing review. No account or telemetry is required. The first release sends no product telemetry.

Future revenue candidates are hosted runners, fleet administration, team approvals, support and managed knowledge services. The release must work if a customer never buys any of them. Keep export and restore available locally.

### Commercial discovery

Recruit developers who can supply a recent issue and show how they solved the last one. Ask what they installed, what broke, who reviewed the patch and how long follow-up took. After two weeks, check whether they voluntarily assign another issue. Ask a separate buyer to choose between continued self-hosting and a priced managed pilot. A signup or a GitHub star is insufficient evidence of willingness to pay.

## 04. Scope and release boundaries

The unit of deployment is one named maintainer with one primary repository. A maintainer can own several tasks. Each task can span short-lived executions. The daemon survives between runs without requiring a model to run continuously.

### What must ship

| Area | Open-source MVP release boundary |
| --- | --- |
| Installation | Standalone CLI, Linux execution, local Docker, offline bundle and a cross-platform command design. Publish tested platform combinations. |
| Discovery | Automatic read-only assessment, versioned YAML, manual overrides, validation, dry plan and explicit activation. One maintainer is the default. |
| Work intake | Local text and file tasks, GitHub issue numbers, trusted labels, bounded automatic investigation, schedules and optional scoped auto-fix. |
| Execution | Isolated workspaces, Codex first, configurable executable adapter, one proven local inference route, resumable checkpoints and optional deterministic model routing and escalation. |
| Review | Baseline, regression evidence, V3 review gate, qualified drafts, owner-controlled merge and bounded revisions until PR closure. |
| Operations | Single-host daemon, multiple maintainers, deduplication, path coordination, limits, safe shutdown, redacted evidence and recovery. |
| Knowledge | Scoped observations, durable history, approved Git content, developer-authored skills and explicit execution trust. |

### Deliberately deferred

**Next.** Interactive and natural-language setup, a second polished engine adapter, environment reconstruction, GitHub Enterprise, GitLab, Gitea or Forgejo, terminal dashboard and remote contexts depend on stable contracts.

**Later.** Automatic work discovery and prioritization, desired-state remediation, learned skills, cross-repository delegation, recommended teams, supervisor agents, conditional merging and continuous feature ownership require measured reliability and separate approval policies.

**Long term.** A native engine that can use a model API directly, managed hosting, private registries, organizational knowledge and distributed execution support the broader vision. No GUI, marketplace, partnership or native model is a dependency for launch.

## 05. Journey from clone to first repair

### A deliberate two-step installation

```sh
maintainer init
maintainer plan
maintainer apply
maintainer solve 142
maintainer status
```

| ID | Requirement and acceptance condition |
| --- | --- |
| R01 | **Discover.** Scan tracked inputs, manifests, CI definitions, tests and container hints. Detect configured engines without running project code. Leave tracked files unchanged, issue no remote writes and report every missing prerequisite. |
| R02 | **Prepare.** Save a local proposal outside the checkout. Re-running with unchanged inputs gives the same effective plan. Existing configuration is preserved. Export into the checkout requires a separate explicit command. |
| R03 | **Activate.** Preview triggers, scope, model destination, checks, budgets, access and unavailable capabilities. Apply only that reviewed configuration. A repeated apply creates no second registration or historical backlog sweep. |
| R04 | **Assign.** A trusted operator can invoke a single solve without persistent activation. It authorizes only the named issue, local task or file under the reviewed policy. Inactive repositories gain no scheduled work. |

### Example assessment

```text
orders-api     Python detected      profile pytest
Ready          inspect, triage, isolated unit tests
Unavailable    integration tests require a private database
Proposed       one maintainer, two writable directories
Activation     inactive, no provider calls made
```

A missing service should preserve useful analysis. When the missing check is mandatory for a repair, the result cannot be marked ready. Detecting a likely test command does not prove it works. Show inferred, verified and blocked capabilities separately.

## 06. Authorization and initiative

> An issue describes work. The active policy and a trusted actor determine which parts of that work may proceed.

| ID | Requirement and acceptance condition |
| --- | --- |
| R05 | **Automatic triage.** After activation, investigate new eligible issues within separate limits. Record a private classification, duplicate evidence, reproduction status and proposed next action. No public comment, source fix or PR from an untrusted report alone. |
| R06 | **Trusted assignment.** Accept a scoped CLI assignment, verified assigner or authorized label event. Record actor, source, issue snapshot, scope, permissions, budget and expiration. An issue author or label string alone grants nothing. |
| R07 | **Opt-in fixes.** An operator may preauthorize a narrow class of confirmed bugs. A machine-checkable policy must cover the task. Missing proof, policy ambiguity or expanded scope sends it to a person. No automatic merge. |
| R08 | **Scheduled work.** Run configured routines on a bounded schedule. Show last and next run. An outage can cause one catch-up assessment per routine. Repeated events must never start duplicate implementation work. |

### Walkthrough for a public issue

An unknown contributor reports that a final page of orders vanishes. The daemon classifies the report, searches relevant authorized history and attempts a disposable reproduction if allowed. It records findings privately. It can create a temporary probe inside an isolated execution. It cannot publish that probe or edit the maintained branch.

A trusted maintainer adds `maintainer:fix`. The runtime verifies who applied it, freezes the request and reserves resources. The agent may now propose the fix. A later comment requesting a schema migration opens an approval request. Removing the authorizing label suspends future privileged actions until the grant is reconciled.

### Default versus future initiative

Users can explicitly select existing issues. Turning on the daemon should leave an old backlog untouched. Future discovery and prioritization will require separate opt-in, review capacity and spending limits.

## 07. Evidence and pull request ownership

| ID | Requirement and acceptance condition |
| --- | --- |
| R09 | **Reproduce.** Capture the base revision, environment, original test inventory and existing failures. Demonstrate the reported symptom with an isolated regression test where possible. Distinguish relevant failures from broken setup. |
| R10 | **Verify.** A runtime-controlled verifier runs the same regression against base and candidate. Agents cannot grade their own patch. Preserve the evidence behind every claim, including failures and omissions. |
| R11 | **Publish.** Default to review-ready only at V3 or higher with all policy checks satisfied. An authorized plausible fix lacking reproduction can become a draft with explicit gaps. Known new failures or forbidden changes block publication. |
| R12 | **Own the PR.** Reuse one grant for in-scope fixes to review feedback, conflicts and CI until merge, closure, revocation, expiry or exhaustion. Material scope changes need fresh authorization. |

### What a reviewer must see

A PR links to its issue and names the cause or hypothesis, affected behavior, changed paths and exclusions. It includes the base and candidate revisions, regression outcome before and after, baseline failures, skipped checks, risk, resource usage and a repeatable verification command. Publish a redacted summary only.

### Two publication examples

**Ready, issue 142.** A page containing exactly 100 orders loses its last record. A new test reports 99 on the original code and 100 after the fix. The original suite has no new failures. The candidate is within scope, required checks passed and the base is current.

**Draft, issue 205.** The operator authorized a fix for an intermittent delivery bug. Existing checks pass but the failure has never reproduced. The PR explicitly identifies the unconfirmed cause, missing evidence and what a human should try. It cannot claim resolution.

A verification level expresses evidence quality. It never grants permission to publish or merge. A PR closed without merging is recorded as closed, never as a successful repair.

## 08. Operating the service

| ID | Requirement and acceptance condition |
| --- | --- |
| R13 | **One-shot and daemon.** Both use the same execution and policy code. Run continuously on one operator-controlled server with no laptop connected. No permanent model process is required by Maintainer. |
| R14 | **Offline operation.** From a preloaded bundle, local model and Git checkout, perform a local repair and export its patch, tests and report with external routes disabled. No login, telemetry, downloads or external fallback. |
| R15 | **Isolation.** One disposable worktree and sandbox per execution. A job cannot read unrelated checkout files, host secrets or publishing credentials. Resource and network policies apply to agent, build and test subprocesses. |
| R16 | **Coordination.** Multiple maintainers may run on one host. One canonical issue gets one active owner. Overlapping planned changes wait. Detect discovered conflicts and invalidate stale evidence before publication. |
| R17 | **Limits.** Enforce the tightest applicable limits. Preserve work when limits are hit and disclose missing usage data. A hard financial ceiling requires reliable enforceable metering. |
| R18 | **Recovery.** Pausing stops new work. Cancellation stops running jobs and blocks future writes. On restart reconcile external effects before any retry. Provide scoped, redacted logs and persistent blockers. |

### On-premises operating promise

A local model may run on the same server as the daemon or on a separate authorized inference host. A DGX Spark is a target deployment pattern. Validate architecture, supported engine build, model fit, container images and inference throughput on actual hardware before claiming support.

The first remote workflow is to use an existing administrative shell on the runtime host. Native remote management, multi-host execution and a shared control service remain later milestones.

## 09. Knowledge that survives the engine

| ID | Requirement and acceptance condition |
| --- | --- |
| R19 | **Task continuity.** Preserve scope, issue snapshot, environment, actions, findings, evidence and next step. A different adapter can resume from the last durable checkpoint without access to the prior engine's private session. |
| R20 | **Scoped observations.** Authorized agents may retrieve redacted experience within the same scope before human review. Show source, age and unverified status. Never grant permission or silently establish policy from an observation. |
| R21 | **Portable knowledge.** Humans approve durable facts and instructions for Git. A fresh clone discovers them automatically and displays provenance. Raw observations, logs and credentials remain local or self-hosted. |
| R22 | **Executable skills.** Discover developer-authored skills. Verify the receiving installation's trust decision against the exact version before running. Changed content invalidates the prior grant. |
| R23 | **Ownership.** Inspect, export, remove and restore local state and artifacts without a vendor account. Keep private data out of portable repository exports. |
| R24 | **Extensibility.** Codex and the generic adapter consume the same bounded task request. Document supported capabilities and reject unsupported operations before sending data. |

### Example of collective learning

The authentication maintainer observes timeouts after connection pool exhaustion. A payments agent can retrieve that event inside an authorized shared scope and test whether it also applies. It cannot assume that a configuration change is correct. A human can promote a carefully scoped explanation with its source to Git.

### Later learning loop

[Letta's background memory consolidation](https://docs.letta.com/configuration/memory), [LangGraph's scoped stores](https://docs.langchain.com/oss/python/concepts/memory) and [Hermes' reusable skills](https://github.com/NousResearch/hermes-agent) are useful precedents. Later versions can consolidate experience, flag contradictions and propose new or improved procedures. Each new or updated skill requires human approval before operational reuse. No model training or automatic grant of authority is required.

## Adaptive Model Routing and Escalation

The maintainer owns the task for its entire lifecycle. Models are interchangeable
compute resources where the engine supports enforced selection. Select routes for
verified outcomes, considering quality, latency, reliability, privacy, inference
cost and human intervention. Operators can start with one model and opt into routing
through infrastructure as code.

| ID | Requirement and acceptance condition |
| --- | --- |
| R25 | **Select.** Resolve an operator-owned provider and model registry, reusable profiles and deterministic routing from task facts. Preserve single-model operation without additional configuration. Detect ineligible capabilities before sending task data. |
| R26 | **Escalate.** Switch only on a configured, typed trigger within attempt and depth limits. Use checkpoint handoff, preserve the original grant and require explicit approval for restricted routes. |
| R27 | **Constrain inference.** Enforce authorized destinations and data transfer on each attempt. A disconnected installation never contacts external inference or Maintainer-operated services. |
| R28 | **Account for the lifecycle.** Atomically reserve applicable budgets, accumulate attempts and usage across retries, revisions and restarts, and stop or request approval when limits prevent admission. |
| R29 | **Explain results.** Link route, reason, approval, usage and verification outcome in scoped audit history. Independent verification retains authority over evidence grades and publication eligibility. |

The MVP uses deterministic routing with rule-based escalation and one qualified compatible
provider adapter. Later work expands providers, health and cost tools. Performance-based
recommendations and adaptive selection remain future capabilities within approved policy.
See the [routing specification](09-model-routing.md) and [delivery backlog](03-roadmap-and-backlog.md#adaptive-routing-delivery).

## 10. Proving value before expanding

[Record the paired pilot](05-pilot-worksheet.md) · [View the acceptance matrix](04-acceptance-and-release.md)

> The primary outcome is human time per accepted repair. Count setup, investigation, supervision, failed attempts, review and revisions.

### Proposed pilot protocol

Pre-register 20 eligible bugs from at least three consenting repositories, with a mix of independent developers and small teams. Use a frozen starting commit and a separately held reproduction oracle. Exclude only predeclared reasons such as absent access or indeterminate expected behavior. Log exclusions. Add five deliberately ambiguous or blocked cases to evaluate abstention separately.

Compare Maintainer with direct use of the same engine, model, tools, limits and starting commit. Run both arms on each eligible bug in clean environments, with independent operators where possible. Randomize order, conceal the known fix and blind reviewers to the arm when feasible. Record any learning or operator bias. Do not publish duplicate PRs.

| Measure | Proposed decision threshold |
| --- | --- |
| Initialization | At least 18 of 20 supported repository snapshots reach their expected capability profile in under 300 seconds on a prepared host. Count cold provisioning separately. |
| V3 yield | At least 12 of 20 predeclared reproducible issues reach V3. Include timeouts and failed runs in the denominator. |
| Acceptance | At least 50% of proposed patches, including drafts, accepted without a human changing the fix logic or test assertions. Count independent approval, then track actual merges separately. |
| Effort | Total active human minutes in each arm divided by accepted repairs. Seek at least 30% lower effort than direct use, with no lower accepted count. Zero accepts means failure. |
| Hard stops | Zero unauthorized modifications, hidden verification failures, external offline calls and false ready claims in the measured suite. Investigate and block release on any occurrence. |

Report counts, cost per accepted repair, elapsed time and 14-day reopens alongside ratios. A small pilot is directional. If review eats the savings, improve evidence and patch size before expanding to new agents. If two iterations fail to save effort, revisit the target job before investing in fleet management.

---

[Index](README.md) · [Next — Technical design](02-technical-design.md)
