# ADR 0005 · Runtime-owned model routing

**Status:** Implemented for the compatible routed patch adapter. Production qualification is open.  
**Date:** 2026-12-27

## Context

Multiple model providers can serve the same maintenance task. A change of model
must preserve authorization, verification, task progress and budget across an
engine boundary and across restarts. Operators also need legacy single-model and
fully disconnected operation.

## Decision

Keep selection and escalation in the existing runtime and policy layers. Use an
optional operator-owned `model-routing.yaml` alongside `installation.yaml`. The
portable manifest continues to reference an engine. Use a separate provider adapter
and broker boundary for credentials, endpoint enforcement and model-aware usage.
Qualify explicit engine model selection or known fixed bindings before routed use.

Use the existing checkpoint, SQLite ledger, grant lifecycle and independent verifier.
Extend ledger admission atomically across all relevant caps and acquire a new fenced
run on a switch. Authorize destination-specific context on every dispatch. Preserve
Adapter v1 through broker sessions or qualified engine mappings.

## Consequences

Initial delivery requires one compatible provider adapter and proof of a local and
authorized hosted binding. Multiple vendors, benchmarking, hardware-aware routing
and performance-based selection can follow. Existing single-engine configuration remains valid. Founder decisions on the first qualified engine pair and default operator
thresholds can be made during B19 qualification.

[Routing design](../spec/09-model-routing.md) · [Delivery backlog](../spec/03-roadmap-and-backlog.md#adaptive-routing-delivery)
