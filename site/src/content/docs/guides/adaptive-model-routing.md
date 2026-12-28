---
title: Adaptive Model Routing & Escalation
description: Configure optional multi-model routing profiles, fallback tiers, approval gates, and atomic budget reconciliation.
---

By default, every agent binds directly to its configured engine in `installation.yaml`. To enable multi-model fallback and escalation, place `model-routing.yaml` alongside `installation.yaml` and validate it against `contracts/model-routing.schema.json`.

## Core rules

- **Engine sandbox stays binding:** The agent's configured `engine` binding still enforces sandbox isolation (`bwrap`/`podman`/`docker`), `networkPolicy`, and host egress boundaries.
- **Data class isolation:** Providers declare permitted data classes (for example `repository`, `approved-knowledge`, or `internal`). Cloud providers require `networkPolicy: allow-broker` plus explicit permission for cloud inference.
- **Secrets outside Git:** Store `secret:NAME` credentials as regular private files at `$MAINTAINER_HOME/secrets/NAME`.
- **Loopback vs remote endpoints:** Plain HTTP is allowed only on loopback addresses for local inference; remote endpoints require HTTPS.

## Operator commands

```sh
maintainer routing validate
maintainer models list
maintainer models test LOCAL_MODEL
maintainer plan
maintainer apply --plan PLAN_ID
maintainer solve --file issue.md --model LOCAL_MODEL
maintainer routing explain TASK_ID
```

### Controlling escalation & approvals

- Pass `--no-escalation` to pin a single bounded solve without automatic tier switching.
- When a route pauses for operator approval, inspect the exact pending model and run:
  ```sh
  maintainer resume TASK_ID --model MODEL --approve-model
  ```
- After updating `model-routing.yaml` policy or budgets, re-run `plan` / `apply`, then authorize the new digest:
  ```sh
  maintainer resume TASK_ID --routing-policy DIGEST
  ```
- If an in-flight inference call terminates with uncertain remote state (`ExitExternalUncertain`, exit code `7`), confirm the remote request has stopped and release its held concurrency slot:
  ```sh
  maintainer routing reconcile TASK_ID RUN_ID --confirmed-stopped
  ```
- Inspect cached telemetry without contacting any provider via `maintainer models status`, or inspect cohort performance with `maintainer routing performance TASK_ID`.
