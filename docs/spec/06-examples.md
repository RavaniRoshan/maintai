# Maintainer Agents • Configuration and protocol examples

[Previous](05-pilot-worksheet.md) · [Index](README.md) · [Next — Contract schemas](07-schemas.md)

These are illustrative fixtures. The names, revisions, usage and measurements are examples. Each block retains its logical file name for use with the [validator](08-validation.md).

- [Connected GitHub daemon](#connected-github-daemon)
- [Disconnected local execution](#disconnected-local-execution)
- [Adapter request](#adapter-request)
- [Adapter event stream](#adapter-event-stream)
- [Review-ready evidence](#review-ready-evidence)
- [Inconclusive draft](#inconclusive-draft)
- [Model routing examples](#model-routing-examples)

## Connected GitHub daemon

A single maintainer with trusted assignment, triage, label triggers and a daily routine. The check alias and engine are bound by the operator.

`examples/connected.yaml`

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

## Disconnected local execution

A local one-shot run. The operator must supply the local model, approved worker and test environment in advance.

`examples/disconnected.yaml`

```yaml
apiVersion: maintainer/v1
kind: Maintainer
metadata:
  name: orders
spec:
  mode: oneshot
  source: local
  agents:
    - name: orders
      engine: local-worker
      instructions: Repair order pagination with regression tests.
      writePaths: [src/orders, tests/orders]
      triggers: [manual]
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

## Adapter request

The engine receives a task, a pinned base and scoped references. The broker resolves only authorized references.

`examples/request.json`

```json
{
  "version": 1,
  "taskId": "t_142",
  "runId": "r_03",
  "base": "1111111111111111111111111111111111111111",
  "mode": "implement",
  "writePaths": [
    "src/orders",
    "tests/orders"
  ],
  "objective": "Keep the final record when an order page contains exactly 100 results. Add a failing regression test.",
  "contextRefs": [
    "issue-142",
    "obs-007"
  ],
  "limits": {
    "remainingSeconds": 900,
    "remainingAttempts": 2,
    "maxOutputBytes": 1048576
  }
}
```

## Adapter event stream

Each line is one JSON object. The result proposes a change. An independent verifier assigns the grade.

`examples/events.jsonl`

```jsonl
{"version":1,"taskId":"t_142","runId":"r_03","sequence":1,"type":"progress","data":{"message":"Testing the full last page case."}}
{"version":1,"taskId":"t_142","runId":"r_03","sequence":2,"type":"usage","data":{"inputTokens":1240,"outputTokens":390,"costMicrosUSD":null}}
{"version":1,"taskId":"t_142","runId":"r_03","sequence":3,"type":"result","data":{"outcome":"proposed","summary":"Candidate diff and regression left in the workspace for independent checks."}}
```

## Review-ready evidence

The same test fails for the expected reason on the base revision and passes on the candidate. The optional integration check was unavailable.

`examples/ready.json`

```json
{
  "version": 1,
  "taskId": "t_142",
  "runId": "r_03",
  "base": "1111111111111111111111111111111111111111",
  "candidateTree": "2222222222222222222222222222222222222222",
  "environmentRef": "env-orders-01",
  "witnessRef": "test-final-row-100",
  "baseWitness": "expected-failure",
  "candidateWitness": "pass",
  "existingFailures": [],
  "newFailures": [],
  "suiteIntact": true,
  "requiredChecksPassed": true,
  "integrationPassed": false,
  "grade": "V3",
  "disposition": "ready",
  "gaps": []
}
```

## Inconclusive draft

The original intermittent symptom has not been reproduced. Keep this proposal in draft and disclose the gap.

`examples/draft.json`

```json
{
  "version": 1,
  "taskId": "t_205",
  "runId": "r_08",
  "base": "1111111111111111111111111111111111111111",
  "candidateTree": "3333333333333333333333333333333333333333",
  "environmentRef": "env-orders-01",
  "witnessRef": "probe-duplicate-mail",
  "baseWitness": "inconclusive",
  "candidateWitness": "inconclusive",
  "existingFailures": [],
  "newFailures": [],
  "suiteIntact": true,
  "requiredChecksPassed": true,
  "integrationPassed": false,
  "grade": "V2",
  "disposition": "draft",
  "gaps": [
    "Intermittent duplicate could not be reproduced. Unit suite passed. A production-like worker configuration is unavailable."
  ]
}
```

## Model routing examples

These examples extend the existing engine bindings with the proposed operator-owned
[routing contract](07-schemas.md#installation-model-routing). They are validated as
design fixtures and load through the Go policy parser. Endpoint hosts,
model IDs, credential references, prices and repository identities stand for values
supplied by the operator.

### Beginner with one model

Use the [existing one-engine disconnected manifest](#disconnected-local-execution)
with the `local-worker` binding from the [operating guide](../OPERATING-GUIDE.md#quick-start-local-disconnected-mode).
A connected installation can likewise use the existing `codex` binding and
[connected manifest](#connected-github-daemon). Omit `model-routing.yaml` in both cases.

### Cost-conscious escalation

The economical route gets two attempts in the cycle before a verified reasoning failure can select the more capable route. Rates are illustrative operator values in integer micro-USD per million tokens.

`examples/routing/cost-conscious.yaml`

```yaml
version: 1
providers:
  hosted:
    adapter: openai-compatible
    endpointURL: https://inference.example/v1
    destination: cloud
    dataClasses:
    - repository
    authRef: secret:hosted-inference
models:
  economical:
    provider: hosted
    modelId: account-fast
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
    pricingMicrosUSDPerMillionTokens:
      input: 250000
      output: 1000000
  advanced:
    provider: hosted
    modelId: account-reasoning
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 65536
    pricingMicrosUSDPerMillionTokens:
      input: 2000000
      output: 8000000
profiles:
  default:
  - economical
  escalation:
  - advanced
routing:
  defaultProfile: default
  escalation:
    maxTotalAttempts: 4
    maxDepth: 1
    cooldownSeconds: 30
    tiers:
    - fromProfile: default
      profile: escalation
      afterAttempts: 2
      'on':
      - reasoning-failure
privacy:
  mode: cloud-only
  allowedProviders:
  - hosted
  allowCloud: true
  allowCloudEscalation: true
budget:
  taskCostMicrosUSD: 2000000
  installationCostMicrosUSD: 20000000
```

### Separate implementation and review providers

Implementation uses a private endpoint. Model-assisted review uses an explicitly authorized cloud endpoint. The independent verifier still determines evidence grade.

`examples/routing/separate-review.yaml`

```yaml
version: 1
providers:
  engineering:
    adapter: openai-compatible
    endpointURL: https://inference.corp.example/v1
    destination: private
    dataClasses:
    - repository
    authRef: secret:engineering
  review-hosted:
    adapter: openai-compatible
    endpointURL: https://inference.example/v1
    destination: cloud
    dataClasses:
    - repository
    authRef: secret:hosted-inference
models:
  coder:
    provider: engineering
    modelId: team-coder
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
  reviewer:
    provider: review-hosted
    modelId: review-model
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
    pricingMicrosUSDPerMillionTokens:
      input: 1000000
      output: 4000000
profiles:
  implementation:
  - coder
  review:
  - reviewer
routing:
  defaultProfile: implementation
  rules:
  - match:
      taskType: review
    profile: review
privacy:
  mode: hybrid
  allowedProviders:
  - engineering
  - review-hosted
  allowCloud: true
budget:
  taskInputTokens: 200000
  taskOutputTokens: 24000
  taskSeconds: 1800
```

### Disconnected DGX Spark target

Preload both models, the compatible serving endpoint, engine and test environment. This example assumes an on-host endpoint serving both identifiers.

`examples/routing/offline-spark.yaml`

```yaml
version: 1
providers:
  on-host:
    adapter: openai-compatible
    endpointURL: http://127.0.0.1:8000/v1
    destination: local
    dataClasses:
    - repository
models:
  fast:
    provider: on-host
    modelId: preloaded-fast
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
    estimatedLocalComputeUnits: 1
  deep:
    provider: on-host
    modelId: preloaded-deep
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 65536
    estimatedLocalComputeUnits: 4
profiles:
  routine:
  - fast
  reasoning:
  - deep
routing:
  defaultProfile: routine
  rules:
  - match:
      taskType: architecture
    profile: reasoning
  escalation:
    maxTotalAttempts: 4
    maxDepth: 1
    cooldownSeconds: 30
    tiers:
    - fromProfile: routine
      profile: reasoning
      afterAttempts: 1
      'on':
      - context-exhausted
privacy:
  mode: local-only
  allowedProviders:
  - on-host
budget:
  taskSeconds: 1800
  maxConcurrentInference: 1
```

### Hybrid with authorized cloud escalation

Routine work stays on-host. A typed verification failure after two attempts can request approval for a cloud tier. This example assumes the parent policy grants the data transfer and the local route has a verified zero external billing bound.

`examples/routing/hybrid.yaml`

```yaml
version: 1
providers:
  on-host:
    adapter: openai-compatible
    endpointURL: http://127.0.0.1:8000/v1
    destination: local
    dataClasses:
    - repository
  hosted:
    adapter: openai-compatible
    endpointURL: https://inference.example/v1
    destination: cloud
    dataClasses:
    - repository
    authRef: secret:hosted-inference
models:
  fast:
    provider: on-host
    modelId: preloaded-fast
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
    pricingMicrosUSDPerMillionTokens:
      input: 0
      output: 0
  advanced:
    provider: hosted
    modelId: account-reasoning
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 65536
    pricingMicrosUSDPerMillionTokens:
      input: 2000000
      output: 8000000
profiles:
  routine:
  - fast
  escalation:
  - advanced
routing:
  defaultProfile: routine
  escalation:
    maxTotalAttempts: 4
    maxDepth: 1
    cooldownSeconds: 30
    tiers:
    - fromProfile: routine
      profile: escalation
      afterAttempts: 2
      'on':
      - verification-failure
      requireApproval: true
privacy:
  mode: local-preferred
  allowedProviders:
  - on-host
  - hosted
  allowCloud: true
  allowCloudEscalation: true
budget:
  taskCostMicrosUSD: 2000000
  onExhaustion: require-approval
```

### Enterprise private inference

The restricted model always requires approval. Provider data and region declarations are enforced against the grant. Daily and monthly limits illustrate Phase 2 controls.

`examples/routing/enterprise-private.yaml`

```yaml
version: 1
providers:
  private-ai:
    adapter: openai-compatible
    endpointURL: https://inference.corp.example/v1
    destination: private
    dataClasses:
    - repository
    - internal
    - restricted
    authRef: secret:private-inference
    regions:
    - eu-private
    maxConcurrentInference: 2
models:
  standard:
    provider: private-ai
    modelId: enterprise-standard
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 32768
    pricingMicrosUSDPerMillionTokens:
      input: 200000
      output: 800000
  restricted:
    provider: private-ai
    modelId: enterprise-reasoning
    capabilities:
    - tool-calling
    - structured-output
    contextTokens: 65536
    requireApproval: true
    pricingMicrosUSDPerMillionTokens:
      input: 2000000
      output: 8000000
profiles:
  standard:
  - standard
  restricted:
  - restricted
routing:
  defaultProfile: standard
  rules:
  - match:
      repository: billing-service
      risk: high
    profile: restricted
privacy:
  mode: private-network-only
  allowedProviders:
  - private-ai
  allowedRegions:
  - eu-private
scopes:
- repository: billing-service
  maintainer: billing
  budget:
    taskCostMicrosUSD: 1000000
    maxConcurrentInference: 1
budget:
  taskCostMicrosUSD: 2000000
  dailyCostMicrosUSD: 20000000
  monthlyCostMicrosUSD: 300000000
  maxConcurrentInference: 2
  onExhaustion: stop
```

---

[Previous](05-pilot-worksheet.md) · [Index](README.md) · [Next — Contract schemas](07-schemas.md)
