# Maintainer Agents

**Product requirements and technical design · Draft 0.1 · 27 December 2026**

Maintainer Agents is a proposed open-source runtime that turns an authorized bug report into a tested pull request or local patch. The first release targets independent developers and small teams. The longer-term goal is a system for running and governing teams of autonomous software engineers.

## Start here

| Document | Use it to |
| --- | --- |
| [01 · Product requirements](01-product-requirements.md) | Review the market, product scope, customer journeys, baseline and routing requirements and pilot thresholds. |
| [02 · Technical design](02-technical-design.md) | Follow the runtime architecture, CLI, configuration, security boundaries, memory and offline deployment. |
| [03 · Roadmap and backlog](03-roadmap-and-backlog.md) | Track the baseline and routing build queues for a solo founder. |
| [04 · Acceptance tests and release](04-acceptance-and-release.md) | Trace baseline and routing tests back to their requirements and record results, evidence and release risks. |
| [05 · Pilot worksheet](05-pilot-worksheet.md) | Measure human effort for 25 paired cases using the same coding engine. |
| [06 · Configuration and protocol examples](06-examples.md) | Compare connected and offline configurations, adapter messages and evidence records. |
| [07 · Contract schemas](07-schemas.md) | Inspect the four baseline JSON schemas and the proposed routing schema. |
| [08 · Example validation](08-validation.md) | Run the fixture checks directly against these Markdown files. |
| [09 · Adaptive Model Routing and Escalation](09-model-routing.md) | Follow model selection, approval, handoff, privacy, admission and recovery. |

## First engineering milestone

Prove one real issue can reach a reviewable fix with a regression test that fails before and passes after. The proposed `maintainer init` assesses the repository without changing the checkout. An explicit `maintainer solve 142` authorizes one task. `maintainer apply` activates ongoing work.

Begin with **B01**, a single consented issue in a small testable repository. Do not expose a maintainer to real write credentials during initial feasibility checks. Capture the direct-agent baseline first. Then test the connected and local execution paths under B02. No pilot repository, hardware model, budget, final license or launch date has been assumed as confirmed.

## Working with the documents

Keep the files together. All internal links are relative. The proposed runtime commands, source paths and configuration names are design examples. The YAML, JSON and Python code is embedded in fenced blocks. The backlog, acceptance tests and pilot worksheet are editable Markdown tables.

The documents specify intended behavior. See [project status](../PROJECT-STATUS.md) for implemented capabilities and remaining qualification.
