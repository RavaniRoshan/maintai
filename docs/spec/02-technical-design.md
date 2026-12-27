# Maintainer Agents • Technical design

[Previous](01-product-requirements.md) · [Index](README.md) · [Next — Roadmap and backlog](03-roadmap-and-backlog.md)

Proposed v1 contracts • Decision draft 0.1 • 27 December 2026 • Companion to the [product requirements](01-product-requirements.md)

- [11. One core, three execution choices](#11-one-core-three-execution-choices)
- [12. Capability map and build order](#12-capability-map-and-build-order)
- [13. CLI contract and operator experience](#13-cli-contract-and-operator-experience)
- [14. Read-only discovery and reconciliation](#14-read-only-discovery-and-reconciliation)
- [15. Declarative contract](#15-declarative-contract)
- [16. Configuration semantics and precedence](#16-configuration-semantics-and-precedence)
- [17. Intake, identity and a durable grant](#17-intake-identity-and-a-durable-grant)
- [18. State transitions and recovery](#18-state-transitions-and-recovery)
- [19. Isolation and trust boundaries](#19-isolation-and-trust-boundaries)
- [20. Agent adapters and model routing](#20-agent-adapters-and-model-routing)
- [21. Independent verification](#21-independent-verification)
- [22. Publication and review ownership](#22-publication-and-review-ownership)
- [23. Scheduling, coordination and budgets](#23-scheduling-coordination-and-budgets)
- [24. Storage and transaction model](#24-storage-and-transaction-model)
- [25. Local API and event contract](#25-local-api-and-event-contract)
- [26. Memory, skills and authority](#26-memory-skills-and-authority)
- [27. On-premises qualification](#27-on-premises-qualification)
- [28. Operations and failure handling](#28-operations-and-failure-handling)

## 11. One core, three execution choices

> Build one Go application with a CLI and a long-running mode. Keep orchestration, verification and authorization in the runtime. Replaceable engines supply proposed changes.

### Deployment boundaries

```mermaid
flowchart TB
  CLI[CLI or schedule] --> Core[Runtime and policy]
  Git[GitHub or local tasks] --> Core
  Core --> State[SQLite and artifacts]
  Core --> Worker[Disposable agent execution]
  Worker --> Model[Approved inference endpoint]
  Worker --> Check[Independent verifier]
  Check --> Core
  Core --> Publish[Guarded publisher]
```

### Three supported paths

**Direct.** A local command acquires the installation lock and executes a single request. If a daemon owns the lock, the CLI sends the same request to it. Direct commands cannot start a second scheduler.

**Persistent.** The daemon owns leases, polling, schedules, limits and cleanup. It can run on a workstation or always-on Linux host. Workers are ephemeral. An idle daemon has no model loop.

**Disconnected.** The host loads a pre-provisioned bundle. Local Git replaces GitHub, an approved local agent uses an on-host endpoint, and publication produces an inspectable patch. A private-LAN profile separately permits an explicit internal inference route. No public egress is needed.

A future remote controller should use the same operations. The initial transport is an owner-only local socket. Keep the hosted control plane outside the launch dependency graph.

## 12. Capability map and build order

The module IDs below are stable ownership boundaries. Each module imports only earlier dependencies through Go interfaces. A composition root connects event producers and consumers. No package directly mutates another module's private tables.

| Module ID | Responsibility | Depends on |
| --- | --- | --- |
| core | Domain records, identity types, errors and clock | None |
| state | SQLite transactions, leases, artifacts, outbox | core |
| policy | Configuration, grants, scopes, quotas and trust | core |
| inventory | Safe discovery, capability report and plans | policy |
| workspace | Worktrees, approved executor, result capture | policy |
| knowledge | History, permission-filtered retrieval and skills | state, policy |
| engines | Codex and executable protocol inside a workspace, with qualified model-control mappings | workspace, knowledge |
| evidence | Counterfactual checks and independent grading | workspace |
| sources | Local intake, GitHub events and identity resolution | policy |
| delivery | Guarded patch export and GitHub publication | evidence, state, policy |
| runtime | Task state, grants, scheduling, orchestration and route decisions | inventory, engines, sources, delivery |
| control | CLI, local socket and daemon lifecycle | runtime |

Routing extends `policy` for registry validation and eligibility, `state` for route
history and reservation transactions, `knowledge` for scoped context projections,
and `runtime` for decisions and recovery. The composition root wires a narrow
inference broker and provider interfaces. Introduce provider adapters as a separate
module depending on `core` and `policy` when B19 lands. Neither provider nor engine
adapters own task transitions or depend on each other.

### Repository conventions

`cmd/maintainer` wires the application. Put each module under `internal/<id>` with colocated unit tests. Use `contracts/` for versioned public wire schemas, `testdata/` for non-sensitive fixtures, `tests/e2e/` for black-box flows and `docs/adr/` for decision records.

Go is the proposed implementation language. At kickoff pin the supported Go toolchain and checksums for the YAML parser, JSON Schema validator, SQLite driver, Docker client, engine binary and images. Verify Linux amd64 and arm64 compatibility before publishing a support matrix. Use a single-host SQLite database on a local filesystem. Defer networked state until there is a shared-writer use case.

## 13. CLI contract and operator experience

All commands below are design contracts. The binary is not part of this specification package. Global `--json` returns a versioned result on stdout, sends progress to stderr and never prompts. Interactive decisions must have explicit noninteractive equivalents.

| Invocation | Effect |
| --- | --- |
| `maintainer init` | Read a checkout and save local proposals. `--export PATH` writes a portable manifest only on request. |
| `maintainer validate` | Check syntax, references and local semantic constraints without contacting a provider. |
| `maintainer plan` | Show the effective delta and a plan ID. `--json` exposes blockers. No tasks, PRs or model calls. |
| `maintainer apply --plan ID` | Recheck inputs and register that exact plan. Interactive `apply` previews and confirms the current plan. |
| `maintainer solve 142` | Authorize one GitHub issue. `--agent NAME` disambiguates multiple maintainers. |
| `maintainer solve --file issue.md` | Treat a bounded file as local task data. Quoted free text also works. Use `--local` for numeric local text. |
| `maintainer daemon start` | Start the foreground service for a service manager. `daemon stop` drains by default. |
| `maintainer status` | Display capabilities, queue, active tasks, access, budget and blockers. `logs TASK` returns redacted events. |
| `maintainer pause --all` | Stop admission and new writes, then checkpoint. `cancel --all` also terminates active execution trees. |
| `maintainer resume TASK` | Reauthorize remaining work and use the latest valid checkpoint. `resume --all` only clears the global pause. |
| `maintainer memory export --out DIR` | Export portable, approved knowledge. `memory list` shows provenance and trust state. |

### Routing commands

These commands extend the existing JSON and exit-code conventions.

| Invocation | Effect |
| --- | --- |
| `maintainer models list` / `models status` | List configured models and report cached health, effective class and capability gaps. No network calls. |
| `maintainer models test MODEL` | Explicitly probe an approved binding with synthetic input. Apply normal authorization, route restrictions and admission. |
| `maintainer routing validate` | Validate the routing file and installation references offline. |
| `maintainer routing explain TASK` | Show recorded decisions, or evaluate local task facts and a selected plan without inference. Include filters, rule and budget reasons. |
| `maintainer solve 142 --model MODEL` / `--no-escalation` | Pin one route or disable automatic switches for this assignment. The same options apply to local solve. |
| `maintainer resume TASK --model MODEL` | Request a manual switch under the current grant. Approval uses the existing task action path with an explicit destination and envelope. Add `--approve-model` to approve the exact pending attempt. |

Models are added by editing operator-owned configuration. `models benchmark MODEL` runs one synthetic sample. `routing performance TASK` reports repository-scoped cohorts. Reauthorize a revised policy with `resume TASK --routing-policy DIGEST` after reviewing and applying the plan. `routing reconcile TASK RUN --confirmed-stopped` records provider completion and releases held concurrency while retaining unverified spend and token bounds. A generated registry editor and fleet-wide cost reports remain future work.

### Exit behavior

`0` successful request, `2` invalid arguments or configuration, `3` missing capability, `4` authorization required or denied, `5` resource limit, `6` verification or execution blocked, `7` external state uncertain. Accepted asynchronous work returns an ID. A successful submission never implies a successful fix.

## 14. Read-only discovery and reconciliation

### From a checkout to a plan

1. Determine the repository identity from an approved host binding and canonical remote ID, or persist a local UUID. Keep checkout location separate. Pin the committed base. Warn on uncommitted changes and never borrow the user's dirty working files.
2. Inspect bounded tracked files without following symlinks outside the tree. Parse manifests, CI and container hints as data. Disable checkout hooks, filters, implicit submodules and project-provided tools. No dependency installation, repository command, network request or inference during ordinary init.
3. Detect a configured engine by approved installation metadata. Distinguish configured, available, tested and blocked. Detect multiple roots, overlapping agents and missing environment inputs. Report uncertain commands as suggestions.
4. Read approved Git knowledge, load any existing declaration and generate a candidate only when needed. Save the proposal under local state. Leave tracked and untracked working files untouched. A first run with missing dependencies can still return useful inventory.
5. Produce a plan keyed by repository ID, base revision, canonical configuration, active generation, installation rules, approved resources and trust decisions. Show additions, revocations, changes in egress and which check commands would execute.
6. With routing configured, inventory may recommend defaults from approved local metadata and save a proposal locally. Ordinary init does not scan the network or probe providers. An explicit `models test` may refresh approved endpoint metadata. Plan shows the selected profiles, potential transfers, approval gates, estimated costs and unknowns without model calls.
7. On apply, recheck identity and plan inputs under the writer lock. Reject a stale plan. In one transaction create or reconcile registrations, schedules and event cursors. Identical re-apply returns the existing generation. Deactivation stops new work and retains history.

### Profile support

Start deep detection with a deterministic Python and pytest fixture, then add a Node project using a locked package manager and declared test script. Unsupported stacks receive inventory and a manual check mapping. The broad repository promise applies to assessment. Publish the smaller tested matrix for executable verification.

### Dirty workspaces and configuration drift

An uncommitted manifest is a preview until locally reviewed. Activation binds a specific configuration revision. A later Git pull may suggest a new plan but cannot silently change authority. Recheck local restrictions at every privileged step and apply revocations immediately.

## 15. Declarative contract

Use the proposed JSON Schema 2020-12 contract in the [manifest schema](07-schemas.md#repository-declaration). The portable declaration lives at `.maintainer/maintainer.yaml`. One file can contain several named agents. Each belongs to the current repository. Both [configuration examples](06-examples.md) pass the structural checks.

```yaml
apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: daemon
  source: github
  agents:
    - name: orders
      engine: codex
      instructions: Repair order pagination with regression tests.
      writePaths: [src/orders, tests/orders]
      triggers: [manual, issue, label, schedule]
      scheduleUTC: "0 2 * * *"
      authorization: trusted
      checks: [orders-unit]
      limits:
        taskSeconds: 1800
        maxAttempts: 3
        maxRevisions: 5
        maxParallel: 1
  verification:
    readyMinimum: V3
    allowDraft: true
  memory:
    observations: scoped
    skills: approved
```

**Proposed defaults.** Generate trusted implementation, manual and issue intake for connected GitHub, scoped observations, a V3 gate, drafts allowed and one execution per agent. Offline proposals default to manual. Generate explicit values. No implicit opt-in to automated fixes.

**Separation.** Bind `orders-unit`, executable location, registry images, model destination, allowed actors, network policy and repository identity in operator-owned installation state. The portable file references names. It cannot supply credentials, shell strings for host execution or trusted actor lists.

## 16. Configuration semantics and precedence

A schema-valid document can still be unsafe or impossible to run. Validate the untrusted input, then resolve it against the local installation. Return errors with stable codes, paths and safe remediation text.

| Input | Rule |
| --- | --- |
| YAML | One mapping, no duplicate keys, aliases, custom tags or implicit object construction. Limit bytes and nesting. Reject unknown API versions and unexpected fields. |
| Paths | Canonical relative directory prefixes, whole segments only. Reject absolute paths, empty segments, dot traversal, ambiguous separators, symlink escapes and case aliases. Check old and new names on rename. |
| Agents | Unique names per repository. Multiple matches require explicit owner selection or a deterministic routing rule. Never run the same issue twice. |
| Schedule | Five UTC cron fields. Parse semantic ranges and enforce a local minimum interval. Required only when schedule is selected. Run a read-only routine unless separately authorized. |
| Sources | Local Git supports manual and scheduled work. GitHub issue and label triggers require connected GitHub. Check connectivity at activation, never during read-only init. |
| Checks | Resolve every alias to operator-approved argv, working directory, immutable environment and required baseline. Unknown aliases block executable verification. |
| Engine | Resolve a pinned executable or container binding. Reject unapproved endpoints, unsupported protocols or insufficient isolation. No implicit shell. |
| Limits | Positive bounds for elapsed time, execution attempts, revision cycles and parallelism. A smaller outer limit wins. Unknown monetary usage is never shown as zero. |

### Effective policy

For permissions, intersect installation, repository, agent and task grants. Explicit deny wins. For required checks and protected paths, use their union. For finite budgets and expirations, take the smallest remaining allowance. Never allow task text or retrieved memory to alter this computation. The [routing configuration](09-model-routing.md#effective-configuration-and-selection) adds scoped preferences within these constraints. Its provider and credential bindings remain operator-owned.

An `auto-confirmed` agent also needs a locally approved auto-fix rule, deterministic eligibility and prior reproduction evidence. Otherwise it waits for explicit authorization. An agent may propose changes to configuration only as an inert report, outside its active source patch.

## 17. Intake, identity and a durable grant

### Choose a pull-based default

A daemon polls authenticated GitHub issue events and known PRs with pagination, conditional requests, a small overlap window and rate-aware backoff. A newly applied plan starts at an activation watermark. Explicitly named old issues remain assignable. Persist the cursor only after durable enqueue. Local schedules use the same task interface without any GitHub calls.

A GitHub App installation is the preferred connected identity. Resolve the stable repository ID and event actor from the provider, then compare with the installation's trusted IDs and current repository access. [GitHub issue events](https://docs.github.com/en/rest/issues/events) provide event data. Ambiguous attribution, bot loops or missing permissions are grounds to wait. A current label without a verifiable event is insufficient.

### Authorization record

| Field group | Stored meaning |
| --- | --- |
| Identity | Grant ID, repository, canonical issue, issuing actor, timestamp, source event and policy revision. |
| Intent | Approved issue snapshot, permitted behavior, task owner, paths, permitted outputs, required evidence and forbidden files. |
| Limits | Deadline, remaining total cost or resource caps and revision count. Preserve across retries and model switches. |
| Inference | Allowed destinations and data classes, routing generation and any approved target model, bounded envelope and expiry. |
| Validity | Active, suspended, expired or revoked, with reason and history. Recheck immediately before each external effect. |

The trusted operator's explicit solve or a verified assignment grants one bounded lifecycle. Use the `maintainer:fix` label for implementation and `maintainer:investigate` for diagnosis only. No general comment command is required at launch. Freeze material issue text at authorization. New text is evidence for review and cannot broaden the grant.

### Optional push intake

If a webhook receiver is added, validate the raw payload signature, deduplicate by provider and delivery ID, enqueue durably and acknowledge promptly. Also deduplicate the underlying logical event across polling and webhook channels. Follow [GitHub delivery guidance](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks). Polling remains sufficient for the initial self-hosted service.

## 18. State transitions and recovery

Separate agent registration, task and execution state. A task can stay open for days with no running container. Store each accepted transition with actor, time, expected generation, prior state, reason and evidence references.

| Task state | Event and next valid move |
| --- | --- |
| received | Dedupe, classify and select a single owner. Route to investigating or blocked. |
| investigating | Capture the issue, scope and optional disposable reproduction. Move to waiting, authorized or blocked. A prior explicit grant may already satisfy waiting. |
| waiting | Verified grant moves to authorized. Revocation, abandonment or expiry halts progress. |
| authorized | Acquire budget and lease, pin base and create isolated execution. Move to implementing. |
| implementing | Capture candidate and regression delta. Move to verifying or blocked. |
| verifying | Fresh checks select a draft, ready proposal or blocker. Only permitted outputs move to publishing. |
| publishing | Persist intent first. Reconcile existing branch, PR or local artifact. Move to in-review or exported. |
| in-review | Approved feedback or CI repair schedules another authorized cycle. Merge or closure terminates work. Material expansion returns to waiting. |
| blocked or paused | Preserve checkpoint and explanation. Resume only after prerequisite, scope and allowance checks. |
| terminal | Merged, closed, exported, declined, cancelled or failed. A reopened issue starts a linked task under a fresh grant in v1. |

**Execution states.** Queued, leased, running, collecting and finished. Terminal execution outcomes are success, error, lost, timeout or cancelled. The task can continue after any safe checkpoint. An execution never mutates an expired lease.

**Model switches.** Checkpoint the current attempt and re-enter authorization and
resource admission for the next execution. Keep the same task, grant and cumulative
ledger. Use existing waiting and blocked states for approvals and unmet prerequisites.
See [escalation lifecycle](09-model-routing.md#attempts-escalation-and-recovery).

**Uncertain writes.** A crash after a push may leave the DB behind GitHub. Reconcile using the task's branch, expected head and PR marker before retrying. If the remote outcome cannot be established, block and surface the uncertainty. Never automatically retry a side effect with an unknown result.

## 19. Isolation and trust boundaries

> Treat issue text, repository code, model output, skills and test commands as untrusted inputs. The host owns all authority to publish and to grant resources.

### Workspace construction

Create a private service-controlled Git store from the pinned commit. Use a detached [Git worktree](https://git-scm.com/docs/git-worktree) per execution, outside the user's checkout. Materialize an allowlisted snapshot into a sandbox with disposable Git metadata if the engine needs it. Never mount the service repository's writable Git metadata or shared object store into the agent.

Collect only regular files and the intended diff. Reject special files, unsafe links, submodule changes, excluded file modes, binary payloads outside policy and changes beyond scope. Reconstruct the accepted patch in a clean runtime-owned checkout. Keep repository hooks, credential helpers and unapproved filters disabled.

### Mandatory controls for v1

| Surface | Enforcement |
| --- | --- |
| Sandbox | Unprivileged user, dropped capabilities, no privileged mode, no host Docker socket, read-only base image and bounded writable scratch. No host home directories. |
| Networking | Deny outbound by default. A separate broker exposes only approved inference. Test stages use no external network. Restrict internal services by explicit profile. |
| Credentials | The publisher holds short-lived GitHub credentials outside workers. The inference broker holds provider secrets and enforces the pinned destination and data policy at dispatch. Untrusted code never receives installation credentials. |
| Impact | Apply CPU, memory, process, disk, output and time limits. If a required limit is unavailable, report blocked before execution. |
| Publication | Protect CI workflows, trust policy, credentials, approval files and repository intelligence. Enforce read and write boundaries independently. |

Review [Docker's security model](https://docs.docker.com/engine/security/) and [resource controls](https://docs.docker.com/engine/containers/resource_constraints/) during implementation. Target one trusted operator per installation. Shared hostile tenancy is out of scope. Require a stronger sandbox profile or decline execution where the host's threat model demands it.

## 20. Agent adapters and model routing

The adapter runs inside the execution boundary with a sanitized environment. It receives a bounded task, context and workspace. The coordinator alone can approve, update authoritative state or publish. The adapter returns a proposal, usage where available and a summary.

See the [request and event examples](06-examples.md#adapter-request) and [wire schemas](07-schemas.md#adapter-request).

The [Adaptive Model Routing and Escalation specification](09-model-routing.md)
defines optional installation-level selection, the provider adapter interface and
the checkpoint handoff. Fixed and opaque model controls have explicit compatibility
rules. Qualification must prove the engine cannot route around the approved boundary.

### Adapter v1

1. Resolve an operator-installed binary and probe capabilities in isolation. Require protocol version, supported modes, patch method, cancellation and metering declarations. Reject incompatible versions before sending repository data.
2. Send one UTF-8 JSON request through stdin. Pass the task ID, run ID, base commit, mode, effective write paths, objective, allowed context references and remaining limits. Never interpolate task data into a shell command.
3. Receive newline-delimited JSON events on stdout. Enforce matching IDs, monotonic sequence numbers, bounded line and total sizes, a single terminal result and valid types. Redact and bound stderr. Missing, duplicate or malformed terminal output fails closed.
4. On success, collect the workspace diff independently. On cancellation, stop the process group and destroy the sandbox. Support checkpoint replay with another compatible engine only after checking model destination, scope and cost.

### Codex first

The [non-interactive guide](https://developers.openai.com/codex/noninteractive/) documents machine-readable execution. The prototype adapter can translate a controlled invocation such as the one below. Query the pinned binary during qualification and keep version-specific mappings inside the adapter.

```sh
codex exec --json --ephemeral --sandbox workspace-write -
```

For investigation use a read-only profile or a disposable reproduction workspace. Do not inherit host session history, project-managed tool servers or unreviewed configuration. Test brokered credential delivery, nested sandbox feasibility and tool execution on the real runner. If the combination is incompatible, block that profile.

For offline qualification, evaluate a local-provider path in the [CLI reference](https://developers.openai.com/codex/cli/reference/) and the generic executable route separately. Neither interface alone proves disconnected operation. Pass the egress-denied acceptance run before advertising a supported combination.

## 21. Independent verification

See the [review-ready and draft records](06-examples.md#review-ready-evidence) and the [evidence schema](07-schemas.md#verification-evidence).

### Re-run the counterfactual

1. Pin base B, image digest, dependency snapshot, test harness, deterministic inputs and required checks. Run and record the original suite on B. Classify existing failures by test identity and error signature.
2. Split the candidate into behavior change P and isolated new regression T. Require review of mixed test-and-product edits that cannot be separated safely. Preserve all original assertions, test discovery and required checks.
3. Run B + T in fresh scratch. Require T to fail for the reported behavior. A missing dependency, syntax error or unrelated timeout is inconclusive. Repeat borderline or flaky outcomes under a bounded policy.
4. Run B + P + T in another fresh environment. Require the same T to pass, the relevant original checks to run and no new or masked failures. Compare actual test inventory and outcomes, including skips, against the baseline.
5. Bind the report to B, candidate tree, test digest, environment and policy. A changed head, base, harness or policy invalidates readiness. Repeat the required checks before promotion.

| Grade | Minimum evidence | Maximum output, subject to scope |
| --- | --- | --- |
| V0 | Investigation only | Private findings and blocker |
| V1 | Plausible patch, verification incomplete | Authorized draft with specific gaps |
| V2 | Relevant checks pass, original bug unconfirmed | Authorized draft |
| V3 | Correct failing witness on base and pass on candidate, with policy gates clear | Ready for human review |
| V4 | V3 plus declared representative integration checks | Ready for review with stronger evidence |

A known regression, weakened suite, denied path, leaked data or stale authorization always blocks publication. An unavailable mandatory check prevents readiness. Allow a draft for missing evidence only where the local policy permits it. A pre-existing failure can coexist with V3 only if explicitly permitted, unrelated and unchanged. Human review still determines semantic correctness.

## 22. Publication and review ownership

### Connected flow

Prepare a stable branch such as `maintainer/orders/t_142` in the runtime checkout. Freeze the proposed tree and expected remote head. Write an outbox intent. Resolve the current base, head, actor validity, budgets and policy before touching the remote. Update only the owned branch under an expected-head condition. Stop if a human or another worker has advanced it.

Use a short-lived [GitHub App installation token](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app) scoped to the registration and required operations. Resolve minimum issue, contents, PR and check permissions through a fixture installation. Protect the default branch independently and omit merge operations from the publisher. Review the [GitHub Actions trust boundary](https://docs.github.com/en/actions/reference/security/secure-use) before enabling CI on generated patches.

Find an existing PR by task marker and head before creating through the [pull request API](https://docs.github.com/en/rest/pulls/pulls). Use one PR per active task. Publish a draft first if remote CI is required. Mark ready only after current evidence and required remote checks pass. If the provider cannot enforce the requested state, leave a draft or export locally. Never silently promote.

### Revision rules

`maintainer review TASK` refreshes the tracked PR. Trusted review requests and
configured failed checks are pinned to the published head. The operator invokes
`resume TASK` to run the revision under the original grant and current verification
policy. An optional daemon poll refreshes the same signals.

An approved review request, actionable CI failure or merge conflict consumes a revision cycle. Re-fetch base and trusted feedback, reapply only in-scope changes and recompute evidence. Do not edit CI to make it green. If a ready PR becomes stale, invalidate the status immediately and return to draft where supported. Escalate conflicting feedback or new access requirements.

### Example review summary

> Issue 142 · V3 · The full page lost its final order. The regression returned 99 records on the base and 100 after the change. No new failures. Database integration was unavailable and was optional for this task.

Link the exact test command, evidence record and changed files immediately below the summary. If a required check is missing, state that gap in the first line of the draft.

### Disconnected flow

Export a candidate patch against the pinned base, a human-readable report and a structured evidence record to a task-specific local directory. Record whether the output is draft or ready for review. No remote branch, issue comment or provider account is needed. A later publish requires a matching target, grant and fresh verification.


## 23. Scheduling, coordination and budgets

### Single-host scheduling

Keep one scheduler per installation. Under a short write transaction, claim a pending event by stable key, find or create its task, select an eligible agent, reserve resources and issue a lease with a monotonically increasing fencing token. Commit before running tools. Workers heartbeat. Only the current token may commit progress or request publication.

Prioritize explicit assignments, then authorized revisions, then routine triage. Add aging and round-robin across repositories to prevent starvation. Apply maximum queued jobs per source and actor. Drop duplicate non-actionable events. Defer excess untrusted work without invoking models.

### Collision handling

Lock the canonical task first, then acquire overlapping path prefixes in sorted order. Read-only jobs can coexist. If scopes are ambiguous, serialize repository writes. Recheck actual diff and touched shared contracts after compilation. Expand a reservation only within a grant, otherwise wait. A worktree prevents checkout collisions but cannot guarantee semantic compatibility. Re-test against current base after other changes land.

### Proposed pilot limits

| Limit | Initial setting and behavior |
| --- | --- |
| Admission | One active execution per agent, two per host. Triage at most ten new reports per repository per day and one running at once. |
| Attempts | Three total execution attempts per implementation or revision cycle. Stop sooner on a repeat of the same unexplained failure. |
| Duration | 1,800 seconds of cumulative active execution per task. Seven calendar days to review before grant renewal. Waiting time consumes no inference. |
| Revisions | Five revision cycles per task. Never replenish task totals on a retry or engine change. |
| Metering | Reserve the upper bound before a metered call, settle reported usage, retain unresolved reservations after uncertain calls and block if a hard ceiling cannot be enforced. Routed attempts reserve all applicable limits in the same transaction. |

These settings are operator-adjustable proposals. Include command, verifier and inference work in the ledger. Apply the smallest allowance across installation, repository, agent and task. No default dollar amount is assumed.

## 24. Storage and transaction model

Use one service-owned local SQLite database for durable state and a private artifact directory for large files. Store timestamps in UTC and IDs as opaque strings. Do not store provider secrets in either. Enable foreign keys, version migrations and use a bounded busy timeout. Keep write transactions short.

| Entity | Key fields and invariant |
| --- | --- |
| repositories, agents | Repository ID, root binding, applied generation, policy digest. Unique agent name within repository. |
| plans, grants | Plan ID, base, effective configuration, actor, scope, expiry and revocation. Preserve the accepted snapshot and later changes. |
| events, cursors | Unique source identity and logical event key, payload reference, received time, processed status and pagination watermark. |
| tasks | Task ID, canonical source, repo, agent, objective snapshot, state, grant, base, remote marker, version. One nonterminal owner per canonical task. |
| executions, leases | Run ID, task ID, step, engine, fencing token, heartbeat, attempt, timestamps, workspace and result. One valid writer per reserved scope. |
| evidence, artifacts | Candidate tree, base, check IDs, environment digest, file reference, grade and invalidation reason. |
| ledger, outbox | Resource reservations and settlements. Unique side-effect key by task, operation, candidate and target. Record intent before I/O. |
| memories, skills | Scope, visibility, provenance, trust, revision, supersession and expiry. Explicit approval binds immutable content. |
| audit | Actor, action, time, target, before and after references, result and redaction status. Append through the service. Routing records link policy, destination, attempt, reservation, approval and verifier outcome. |

### Recovery sequence

Take a consistent database backup with referenced artifacts and a manifest. Restore into an isolated directory with all registrations paused. Check schema and artifact integrity, rebind local credentials, expire stale leases and reconcile remote heads before resuming. Never replay a publication from a restored queue blindly. Test restore on a fresh machine during release qualification.

## 25. Local API and event contract

The CLI and a future dashboard use one operations layer. Direct mode calls it in process. Daemon mode uses an owner-restricted local socket with peer checks. Linux is the initial service target. Access to the socket is privileged. No network listener is enabled by default.

| Proposed v1 operation | Request | Result |
| --- | --- | --- |
| POST /v1/plans | repoId, configRef, expectedBase | planId, generation, changes, blockers |
| POST /v1/applications | planId, expectedGeneration | applied generation or stale conflict |
| POST /v1/tasks | repoId, source, agent, intent | accepted taskId and state |
| GET /v1/tasks/{id} | Optional event cursor | authorized summary, nextAction, evidence |
| POST /v1/tasks/{id}/actions | approve, resume, pause or cancel, expectedVersion | new state or denied reason |
| GET /v1/events | repoId, after, limit | scoped redacted events and next cursor |
| POST /v1/control | pauseAll, cancelAll or resumeAdmission | affected counts and global state |

### Mutation semantics

Require a request ID, idempotency key and a verified local actor. Derive actor from the transport. Reject user-supplied identity. Store key, actor, route, payload digest and response. Repeat an identical request with the same result. A changed payload under one key returns conflict. An initial accepted task returns 202.

```json
{
  "version": 1, "taskId": "t_142", "sequence": 19,
  "type": "evidence.graded", "runId": "r_03",
  "data": {"grade": "V3", "nextAction": "publish"}
}
```

Use 400 for malformed input, 403 for denied actions, 409 for stale or conflicting state, 422 for missing capability, 429 for resource exhaustion and 503 for temporary dependencies. Include code, safe message, retriable flag and correlation ID. Bound replay pages and recheck visibility at read time.

## 26. Memory, skills and authority

### What travels

| Layer | Storage, access and invalidation |
| --- | --- |
| Task checkpoint | Current objective, step, scope, base and result references. Local to an authorized task. Revalidate on resume and filter each model handoff for the destination. |
| Raw experience | Redacted, source-linked observations in local or self-hosted state. Other agents see matching authorized scopes automatically as untrusted evidence. |
| Approved knowledge | Versioned Markdown under `.maintainer/knowledge/`. Human review records provenance and applicability. Discovery is automatic. Receiving policy determines trust. |
| Executable skill | Developer-authored files under `.maintainer/skills/`. A trusted grant binds the complete content, dependencies, allowed tools, scope and version. A change disables execution until reapproved. |

At retrieval, restrict candidates by principal, repository, component, data classification and model destination before search. Use explicit references and keyword matching first. Limit results by size. Keep untrusted passages visibly separate from instructions. Re-check current access for cached results. A high relevance score never promotes an observation.

### Review and portability

Human promotion creates a reviewable Git proposal with author, source references, applicable paths, approved commit, review date and superseded IDs. Keep confidential sources local. A reviewer can retract or supersede a fact. A code or policy change may flag it as stale. A fresh clone imports approved public context without importing private histories.

### Retention proposal

Remove transient workspaces after artifact capture. Use configurable defaults of seven days for blocked workspaces and 30 days for redacted run artifacts after closure. Keep open-task evidence through review. Offer private backup separately from portable export. Exclude secrets and raw model reasoning. Audit deletions and handle expired references explicitly.

Self-generated skills, background consolidation and organization-wide learning are later features. Candidate procedures may run only as controlled experiments in isolated validation. Human approval is mandatory for new or changed operational skills.

## 27. On-premises qualification

### Package and install

1. On a connected build machine, prepare a per-architecture bundle with the CLI, daemon mode, pinned adapter, image archives, fixture repository, check dependencies, documentation, license inventory and integrity manifest. Identify which model weights the operator must supply separately.
2. Import on the target host through an approved channel. Verify the manifest, match architecture and load images locally. Disable automatic pulls, update checks, telemetry and external credential lookups.
3. Bind an approved installed model endpoint and a local engine profile. Test turn completion, tool calls, workspace writes, cancellation and structured results with a disposable fixture. Block an incompatible combination without provider fallback.
4. Run init, plan, local solve and artifact export with external routes denied. Inspect host and sandbox connection logs, including DNS attempts. Restart the daemon and re-open the report using only local state.

### Acceptance matrix

| Profile | Required proof |
| --- | --- |
| Single Linux workstation | Local execution and inference. Close the CLI and confirm the daemon completes the accepted task. |
| On-premises server | Start the daemon under a service manager. Disconnect the operator. Reconnect via existing shell and verify exactly one completed result. |
| Separate model host | Allow only configured private routes through a broker. Loss of the endpoint pauses legacy single-binding work. With routing, an explicitly authorized private fallback may be used. |
| Fully disconnected | Preload everything. Verify no nonlocal requests, including startup and error paths. The local artifact replaces a hosted PR. |
| DGX Spark target | Qualify the actual Linux arm64 build, images, engine, memory pressure, throughput and safe parallelism. Publish the exact tested model profile or mark it unverified. |

### Scope of the guarantee

A local model server alone cannot make the complete workflow offline. Check agents, authentication, tool downloads, tests, dependency installation and backup separately. Hosting the entire runtime and serving inference to another machine are both supported design goals. Native remote CLI control is deferred.

## 28. Operations and failure handling

### Maintainer health

Expose queue age, active leases, budget remaining, blocked reasons, provider reachability, stale evidence, last successful poll and pending external effects. A daemon is live when its event loop responds. It is ready for a particular task only when the required local capabilities and grants are available.

| Signal | User-visible response and recovery |
| --- | --- |
| Baseline red | Identify failing checks and compare by identity. Pause a repair where the original failure obscures the witness. Preserve the baseline. |
| Missing model or dependency | Keep the inventory and report the precise missing component. Permit local retry after a user installs it. |
| Grant revoked during a run | Deny new tool and publication actions, terminate privileged execution and preserve permitted evidence. Reconcile any write already sent. |
| Provider rate limit or outage | Persist cursor, honor retry delay and cap retries. Reconcile before retrying writes. For inference, use only declared and authorized fallback or preserve a checkpoint and pause. |
| Repeated or flaky failure | Preserve contradictory outcomes, withhold V3 and ask for a deterministic fixture. Never silently retry until green. |
| Host restart or disk pressure | Stop new reservations, fence abandoned jobs, reconcile artifacts and leases, prune disposable state and resume only safe steps. |
| Concurrent human update | Preserve the human branch, invalidate stale evidence and re-plan from the new base. Escalate unexpected edits. |

### Audit and release requirements

The operator can trace issue to grant to execution to diff to evidence to publication. Record commands in bounded, redacted form, destinations, cost attribution and human decisions. Redact before writes and before display. Never record private reasoning. Expose local summaries with explicit export only.

A global pause fences publication as well as admission. Cancellation terminates active work and invalidates leases. A sent third-party request can still complete. Display uncertain effects until reconciled. Neither command deletes a user's checkout or automatically reverts a shared branch.

---

[Previous](01-product-requirements.md) · [Index](README.md) · [Next — Roadmap and backlog](03-roadmap-and-backlog.md)
