# Maintainer Agents • Configuration and protocol examples

[Previous](05-pilot-worksheet.md) · [Index](README.md) · [Next — Contract schemas](07-schemas.md)

These are illustrative fixtures. The names, revisions, usage and measurements are examples. Each block retains its logical file name for use with the [validator](08-validation.md).

- [Connected GitHub daemon](#connected-github-daemon)
- [Disconnected local execution](#disconnected-local-execution)
- [Adapter request](#adapter-request)
- [Adapter event stream](#adapter-event-stream)
- [Review-ready evidence](#review-ready-evidence)
- [Inconclusive draft](#inconclusive-draft)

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

---

[Previous](05-pilot-worksheet.md) · [Index](README.md) · [Next — Contract schemas](07-schemas.md)
