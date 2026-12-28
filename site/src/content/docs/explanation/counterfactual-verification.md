---
title: Counterfactual Verification (V0–V4)
description: How Maintainer independently proves a candidate patch fixes a bug without self-grading or weakening the baseline test suite.
---

Coding agents never verify their own work. Instead, `internal/evidence` treats the agent's workspace output as an untrusted proposal and reconstructs clean temporary environments to evaluate counterfactual evidence.

## How the three-way check works

From the base commit `B` and the sandbox diff confined to allowed `writePaths`, the verifier cleanly separates:

- `P` — Implementation source changes
- `T` — Test / regression witness changes (classified against configured `testPathPrefixes`)

It then executes the repository's configured check commands (`pytest --junitxml`, `go test -json`, or `node --test --test-reporter=tap`) inside isolated `--network=none` sandboxes across up to three clean trees:

1. **Base tree (`B`):** Captures existing baseline test inventory and pre-existing failures (`existingFailures`), plus baseline check integrity (`broken-import` or syntax/collection setup failures stay inconclusive rather than misreporting fixes).
2. **Base + Witness (`B + T`):** Runs the newly proposed regression test on the unpatched base commit. To prove reproduction, the witness **must fail on the bug behavior** (`baseWitness: "expected-failure"`).
3. **Candidate (`B + P + T`):** Applies both implementation patch and witness test together. The candidate must pass all required checks (`candidateWitness: "pass"`), introduce zero regressions (`newFailures: []`), and preserve baseline test coverage (`suiteIntact: true`).

## Verification grades

| Grade | Meaning | Default Publication Gate |
| --- | --- | --- |
| **V0 · Investigated** | Task triaged or read-only analysis recorded; no passing patch verified | Triage / blocked |
| **V1 · Proposed** | Candidate diff exists, but failed checks or lacked witness proof | Blocked or explicit draft if `allowDraft: true` |
| **V2 · Tested** | Candidate passes existing tests (`B + P + T`), but lacks failing base witness on `B + T` | Explicit draft when permitted |
| **V3 · Reproduced and fixed** | Witness fails on `B + T`, passes on `B + P + T`, `suiteIntact: true`, required checks pass | **Minimum for review-ready PR** |
| **V4 · Integration verified** | `V3` plus configured integration/system test gates (`integrationPassed: true`) | Extended release/CI readiness |
