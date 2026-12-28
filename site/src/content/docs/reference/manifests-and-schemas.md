---
title: Manifests & Contract Schemas
description: Repository manifest structure, operator configuration, Draft 2020-12 contract schemas, and evidence output structure.
---

Maintainer enforces strict Draft 2020-12 JSON Schema validation embedded directly into the binary via `contracts/` and validated in CI (`make validate-spec`).

## Embedded contract schemas (`contracts/`)

- [`maintainer.schema.json`](https://github.com/RavaniRoshan/maintai/blob/main/contracts/maintainer.schema.json) — Validates repository `.maintainer/maintainer.yaml` manifests (`apiVersion: maintainer/v1`, `kind: Maintainer`)
- [`model-routing.schema.json`](https://github.com/RavaniRoshan/maintai/blob/main/contracts/model-routing.schema.json) — Validates optional `$MAINTAINER_HOME/model-routing.yaml` routing profiles and fallback tiers
- [`request.schema.json`](https://github.com/RavaniRoshan/maintai/blob/main/contracts/request.schema.json) — Adapter v1 stdin request payload
- [`event.schema.json`](https://github.com/RavaniRoshan/maintai/blob/main/contracts/event.schema.json) — Adapter v1 NDJSON stdout frames (`progress`, `usage`, `result`, `error`)
- [`evidence.schema.json`](https://github.com/RavaniRoshan/maintai/blob/main/contracts/evidence.schema.json) — Counterfactual verification record (`V0`–`V4`)

## Connected repository manifest (`.maintainer/maintainer.yaml`)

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

## Example verified `evidence.json` (`V3` ready)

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
