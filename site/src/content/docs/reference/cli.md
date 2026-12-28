---
title: CLI Commands & Exit Codes
description: Complete command reference, JSON output contract, and deterministic process exit codes for Maintainer Agents.
---

All subcommands accept the global `--json` flag (`maintainer [--json] <command> [flags]`) to emit structured JSON payloads suitable for automation.

## Command summary

| Command | Usage | Description |
| --- | --- | --- |
| `init` | `maintainer init [--repo PATH] [--export PATH] [--force]` | Read-only discovery of language/build/test capabilities and `.maintainer/maintainer.yaml` proposal |
| `validate` | `maintainer validate [--repo PATH] [--file PATH]` | Validate manifest syntax, Draft 2020-12 schema, protected paths, and installation bindings |
| `plan` | `maintainer plan [--repo PATH]` | Compute deterministic policy diff and verification plan preview |
| `apply` | `maintainer apply [--repo PATH] [--plan ID]` | Register validated plan into local SQLite state |
| `solve` | `maintainer solve [--repo PATH] [--agent NAME] [--file PATH \| --local TEXT] [--out DIR] [--async]` | Execute bounded repair pipeline (or target issue ID for connected repos) |
| `daemon` | `maintainer daemon start [--foreground=true\|false] \| stop \| health` | Start, stop, or inspect the owner-only Unix socket daemon |
| `pause` | `maintainer pause --all [--reason TEXT]` | Pause global admission and outbound writes immediately |
| `cancel` | `maintainer cancel --all` | Cancel active worker process groups cleanly |
| `resume` | `maintainer resume [--all \| <task-id>] [--repo PATH] [--engine NAME] [--model M] [--approve-model] [--routing-policy DIGEST]` | Clear global pause, switch engines, or resume review/approval-gated tasks |
| `status` | `maintainer status [--repo PATH]` | Inspect registration state, tasks, and verification grades |
| `logs` | `maintainer logs <task-id>` | Print redacted task event and execution logs |
| `review` | `maintainer review <task-id>` | Poll tracked PR status and allowlisted CI checks at expected head |
| `models` | `maintainer models list \| status \| test MODEL \| benchmark MODEL` | Inspect, test, or benchmark configured model bindings |
| `routing` | `maintainer routing validate \| explain TASK_ID \| reconcile TASK_ID RUN_ID --confirmed-stopped \| performance TASK_ID` | Validate routing config, explain decisions, reconcile uncertain slots, inspect cohorts |
| `memory` | `maintainer memory list \| export \| approve-skill [...]` | List scoped observations, export approved memory, or approve skill hash digests |
| `backup` | `maintainer backup create --out DIR \| restore --from DIR --home NEW_HOME` | Create verified backups or restore state safely with `pausedAll = true` |
| `bundle` | `maintainer bundle export --out DIR \| verify --from DIR` | Export or offline-verify schemas, templates, notices, and `SHA256SUMS` |
| `version` | `maintainer version [--json]` | Print build version, Git commit, Go toolchain version, and `os/arch` |

## Exit codes

| Exit Code | Constant Meaning |
| --- | --- |
| `0` | Success |
| `2` | Invalid CLI usage, config syntax, or schema validation failure |
| `3` | Missing runtime capability (`bwrap`, container daemon, or unbound engine/check) |
| `4` | Authorization denied (untrusted actor, insufficient grant scope, API `401`/`403`) |
| `5` | Resource limit or budget exhausted |
| `6` | Blocked / verification failed (`V3` counterfactual requirement or skill trust mismatch) |
| `7` | External state uncertain (ambiguous remote provider or publication failure requiring inspection/reconcile) |
