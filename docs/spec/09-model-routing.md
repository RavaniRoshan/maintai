# Maintainer Agents • Adaptive Model Routing and Escalation

[Index](README.md) · [Technical design](02-technical-design.md#20-agent-adapters-and-model-routing) · [Configuration contract](07-schemas.md#installation-model-routing) · [Examples](06-examples.md#model-routing-examples)

**Status:** MVP routing implemented for the compatible patch adapter. See [project status](../PROJECT-STATUS.md) for qualification and deferred work.

## Ownership and compatibility

The maintainer owns the engineering task throughout intake, investigation, implementation, verification and PR follow-up. The runtime owns its grant, task state, checkpoint, memory, attempt history and budgets. A model supplies inference for a bounded execution. Optimize for total cost per verified outcome, including failed attempts, review and human intervention. Treat quality, latency, reliability, privacy and resource consumption as explicit tradeoffs.

An installation without `model-routing.yaml` uses its existing engine binding and single-model behavior. The optional operator-owned file lives alongside `installation.yaml`, outside the checkout. The portable repository declaration still names a maintainer and engine. Routing rules refer to repository identities and maintainer names already known to the installation. Applying a routing-enabled plan pins the routing digest with the existing configuration generation. One-shot solves authorize the equivalent snapshot. Revocations and tighter live limits also apply at each decision.

## Provider and engine boundaries

```mermaid
flowchart LR
    R[Runtime and policy] --> E[Coding-agent engine adapter]
    R --> B[Inference broker]
    E -->|Scoped inference session| B
    B --> P[Model-provider adapter]
    P --> L[Local or private endpoint]
    P --> C[Explicitly approved cloud endpoint]
    E -->|Proposal| V[Independent verifier]
    V --> R
```

A provider adapter translates the selected model, request, cancellation and bounded usage into the endpoint protocol. The inference broker owns destination enforcement, credentials, admission and metering. An engine adapter owns the coding tool invocation, workspace and protocol normalization. The runtime selects the route outside both adapters. Provider adapters expose compatibility and metering metadata, bounded inference and usage reporting, and optional health probing. A provider binding supplies an operator-approved endpoint and adapter kind. If a provider offers multiple endpoints, register each as its own binding so approval and audit distinguish the targets. Credential references are resolved at dispatch outside the workspace. Unauthenticated endpoints need no credential reference. Provider discovery and reported capabilities are advisory. An operator can override detected capabilities. Compatibility and isolation checks still apply.

The initial compatible adapter targets approved OpenAI-compatible local, private and hosted endpoints. The HTTP local profile uses a numeric loopback address and denies redirects to other origins. Private and hosted qualification must verify transport, effective destination and allowed data classes before use. OpenAI, Anthropic, Google, Azure OpenAI, Amazon Bedrock, OpenRouter, Ollama, vLLM, LM Studio, llama.cpp, enterprise gateways and user-defined adapters are possible integrations. Each supported combination needs explicit qualification. A gateway's effective destination includes its upstreams. An opaque upstream fails restrictions that require known destinations.

Engines with verified model controls receive the route through a pinned adapter mapping or a broker session restricted to one destination and model. An engine with a fixed model may participate through a separately qualified engine binding. A switch between those bindings uses the same checkpoint contract. An opaque engine can continue in legacy single-binding mode where existing policy permits it. A routed profile is ineligible if the runtime cannot enforce its selected model, egress, capabilities or hard usage ceiling. No Adapter v1 wire change is required for brokered or fixed-model bindings. Engines that need new wire fields require explicit capability negotiation in a later contract revision.

## Effective configuration and selection

The registry maps model names to provider, provider model ID, optional revision, capabilities, context window, reasoning options, pricing, local estimates, resource constraints and concurrency caps. Profiles are user-named ordered model lists. Model health is dynamic local state with age and provenance. Its values are unknown, available, degraded or unavailable. Expired observations revert to unknown. Runtime errors may suspend a route within the configured cooldown. Operator-configured `enabled: false` overrides health. Hardware and latency estimates are metadata in Phase 1 unless required by admission policy. Mandatory constraints with no enforceable signal block admission. Pricing and capabilities have no built-in vendor defaults.

Default preference and matched rules resolve from installation → repository → maintainer → authorized task → execution override. Configuration rules use exact IDs. Treat an omitted repository or maintainer selector as global at that level. Explicit repository and maintainer selectors increase specificity in that order. Rules use ordered first-match within each level. The optional `scopes` entries apply additional privacy and budget restrictions to a repository or named maintainer. Every matching restriction applies. All fields in a selector must match. A narrower match can choose a different preference. Equal-specificity rules use declaration order. Task and execution overrides come from trusted operator actions, with the task override persisted and the execution override applying to its named attempt. A manual pin selects one model and disables automatic switching until removed by an authorized action. `--no-escalation` disables post-dispatch automatic switches, including fallback. An explicitly approved manual escalation can replace a pin under the same grant rules.

Authorization always intersects applicable grant, plan, installation, repo, maintainer and task restrictions. Deny wins. Required capabilities, checks, approvals and protected paths accumulate. Take the tightest remaining resource ceilings. Rule selection never grants permissions. Filters use runtime-derived facts. Untrusted issue text, retrieved observations and model suggestions cannot declare a lower risk or authorize a destination. File selectors use canonical repository-relative prefixes and known planned or observed paths. Unknown facts cannot satisfy a selector. Reevaluate new facts before dispatching again. Material scope changes return to authorization.

| Inference mode | Eligible destination classes |
| --- | --- |
| `local-only` | On-host only |
| `local-preferred` | On-host first, then explicitly allowed private or cloud destinations |
| `private-network-only` | On-host and approved private routes |
| `hybrid` | Explicitly allowed on-host, private and cloud routes in policy order |
| `cloud-only` | Explicitly approved cloud routes |

Disconnected operation intersects every mode with on-host only. Private-LAN operation is separately authorized. Cloud use needs both an allowed provider and explicit cloud permission. The top-level cloud flags default to false. Absent scoped cloud flags inherit the outer decision. A scoped false narrows it, and a scoped true cannot expand it. An escalation selecting a cloud route additionally requires explicit cloud escalation permission and any tier approval. Destination admission checks data classifications and residency, model and endpoint identity, capabilities, context fit, engine compatibility, health and resource bounds. The initial choice is the first eligible candidate in policy order, with local-first ordering in `local-preferred`. Each rejected candidate gets a reason. A restricted candidate selected by policy waits for approval instead of silently skipping to a less restricted route. Phase 1 skips statically inadmissible candidates and uses bounded fallback for observed provider failures through a tier with `on: [provider-unavailable]`. Profile order is stable and a failed provider is excluded while its cooldown applies. Active health probing and richer fallback policies follow in Phase 2.

```mermaid
flowchart TD
    A[Resolve pinned plan and live restrictions] --> F[Filter candidates by scope and capability]
    F --> C{Eligible route available?}
    C -->|No| X[Save checkpoint and report blocker]
    C -->|Yes| P{Approval required?}
    P -->|Yes| W[Wait for authorized approval]
    P -->|No| B[Reserve budget and lease atomically]
    W -->|Approved| A
    B -->|Admitted| D[Dispatch bounded context]
    B -->|Denied| X
```

## Attempts, escalation and recovery

Classify outcomes from runtime evidence. Implementation failures, insufficient capabilities, context exhaustion and repeated failure to reproduce can indicate a model limitation when the environment and witness are sound. Unresolved tests, CI failures, repeated reviewer rejection and lack of progress qualify only after checking evidence and excluding flaky, unrelated or environmental causes. Missing dependencies, broken setup, stale base and sandbox failures need prerequisite repair or replanning. Outages and rate limits use a bounded delay or authorized fallback. Permission, isolation and scope changes pause for reauthorization. Architectural complexity and high risk can require a stronger profile or approval without broadening scope.

Apply the first matching configured escalation tier in declaration order using typed outcome, the current attempt count within its cycle and other selectors where supported. Tier thresholds are minimum counts for the cycle. Omit the escalation block to disable automatic model switching. Evaluate tiers only before a new execution. Check the durable total-attempt cap across the routed task, the existing per-cycle limit, remaining time and spend, maximum escalation depth and cooldown. One inference-bearing execution dispatch counts as an attempt even when its result is lost. Predispatch rejects consume no attempt and have a bounded candidate search. Track visited route edges per cycle, reject self-edges and revisits on a switch path, and bound provider failures with a persisted cooldown or circuit breaker. Retrying the current route still consumes a distinct attempt. A later simpler task starts from its own defaults. No switch inherits another task's higher tier.

```mermaid
stateDiagram-v2
    [*] --> Running
    Running --> Verifying: collect candidate
    Verifying --> Complete: evidence and output gates satisfied
    Running --> Checkpointed: typed execution outcome
    Verifying --> Checkpointed: verification or review feedback
    Checkpointed --> Waiting: approval or cooldown required
    Checkpointed --> Blocked: prerequisite or limit
    Checkpointed --> Running: retry or approved switch
    Waiting --> Checkpointed: revalidate on resume
    Complete --> [*]
```

These are decision steps within the existing task and execution state machine. Use `waiting` for an approval and `paused` or `blocked` for a retryable prerequisite or limit. Preserve the task ID and use a new run and lease for each admitted attempt. A qualified actor approves the exact task, target model and destination, data scope, route generation, maximum additional envelope and expiry. Recheck all restrictions after approval. Fresh authorization can issue a new bounded envelope explicitly. Prior consumption remains in history and in any applicable cumulative limit.

### Checkpoint handoff

Persist a versioned runtime-owned checkpoint at attempt boundaries. Include the original issue snapshot and acceptance criteria, grant and policy references, base revision and workspace snapshot or validated diff references, findings and reproduction steps, previous attempts, evidence and failure summaries, remaining work and budget references, and applicable approved knowledge and skills. The receiver gets a bounded projection through Adapter v1's objective, context references and remaining limits. Budgets are recomputed from the ledger. Revalidate the base, artifact identities, grant, skills and evidence applicability before using prior work. Resume in a fresh isolated workspace from permitted artifacts. Reproduce only when the base, candidate or environment invalidates the applicable evidence.

Classify and authorize each reference and the final payload for the destination at dispatch. Include source, prompts, logs, diffs, memory, skills and knowledge in the data decision. Exclude disallowed references. Block if required context cannot be sent safely. Hidden model reasoning, secrets and provider-private sessions are outside the handoff. A model-assisted review or proposed regression test remains untrusted. The broker and qualified engine enforce readable inputs as well as explicit references. If an engine can read broader workspace content and put it in prompts, use a reduced snapshot or block the route. V3/V4 require the existing independent counterfactual and policy gates on the exact candidate, regardless of the model.

## Budgets, resources and audit

Before sending inference, bound input and output tokens or approved resource units using the effective route. Estimate monetary exposure using versioned rates in integer micro-USD per million tokens, with conservative uncached estimates where cache use is unknown. Reserve the enforceable upper bound, including retries the adapter may make internally. Each internal attempt must be visible to the broker and count against the same attempt ceiling, or internal retry must be disabled for that binding. Meter elapsed time, token classes and local usage separately. Local inference can omit financial pricing and use GPU time, concurrency or operator-assigned resource estimates. Estimates do not replace a hard limit's enforceable measurement.

Extend the existing SQLite ledger through `internal/state` transactions. Check and reserve all applicable task, canonical issue, PR lifecycle, maintainer, installation and UTC daily/monthly limits atomically, including provider/model slots. Use stable attempt keys and fenced leases with idempotent settlement. Charge dispatches to their UTC admission windows, include outstanding reservations and preserve cumulative totals across retries, restarts and revisions. A new reservation always competes with settled usage and outstanding holds. Bound local GPU utilization or GPU time only where the runtime can enforce the configured cap. Phase 1 enforces task cost, attempts, time, tokens, concurrent slots and shared installation limits. Expanded billing windows, issue/PR/maintainer reporting and hardware metering follow in Phase 2. An implementation must reject configured required limits it cannot enforce.

For a hard monetary or token ceiling, reject unknown pricing or unbounded execution before dispatch unless a qualified independent meter can enforce a known upper bound. If reporting fails after dispatch, retain the upper-bound reservation and mark usage unknown pending reconciliation. If a call outcome is uncertain, keep its exposure and concurrency slot reserved and reconcile before retrying. Operator confirmation that the request stopped releases the slot while retaining unknown monetary and token exposure. A purely local resource-capped policy can operate without money metering. If funds are insufficient, stop safely or wait for the configured approval. Approvals cannot exceed outer limits without a separately authorized policy and grant change.

Record append-only scoped decisions for candidate filtering, selection, retry, fallback, escalation, approval and denial. Include task/run/attempt IDs, route and policy digest, provider and model revisions, reason codes, duration, estimated/reserved/actual cost, token and resource usage, remaining balance, approval references and verification outcome. Link later evidence and PR outcomes by ID. Redact endpoints where sensitive, credential references, prompts and private repository data from operator-facing output. Keep records in authorized local or self-hosted storage. Correlate attempts with success and human review effort before comparing model value.

## Operator interface and rollout

See [CLI commands](02-technical-design.md#routing-commands) and [delivery backlog](03-roadmap-and-backlog.md#adaptive-routing-delivery). Ordinary discovery reads configured endpoint metadata and local inventory. Explicit probes may contact only operator-selected, approved destinations using synthetic data, with normal resource admission for inference. A disconnected kit preloads its engine, provider adapter, model weights, images and dependencies. It can run without Maintainer accounts, billing endpoints, updates, telemetry or renewals.

Phase 1 uses deterministic rules and a single compatible adapter plus qualified engine mappings. Phase 2 adds provider adapters, richer conditions, circuit-breaker health probes, hardware-aware selection, benchmarks and cost reports. Phase 3 may use scoped observations to recommend or select routes within an explicitly delegated policy. Measure cost per resolved issue and accepted PR, first-attempt and verification success, regression and escalation rates, provider reliability, time to resolution, resource consumption and human intervention. Keep provenance and sample size with observations. Within-profile historical ranking is opt-in through `routing.historicalRanking`. For a task with no prior attempt or pin, compare candidates with sufficient samples under the same repository, policy digest and destination class. Prefer a lower settled cost per verified task only when the observed verification rate is at least as high as the initial candidate’s. Candidate eligibility and approval still apply. Policy edits, expanded delegation and cross-scope promotion require human approval using the existing knowledge and trust process.
