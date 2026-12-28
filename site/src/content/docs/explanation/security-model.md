---
title: Security & Threat Model
description: Security boundaries treating repository inputs, issue bodies, model outputs, knowledge files, and repo scripts as untrusted.
---

Maintainer Agents assumes that any repository checkout, issue comment, skill markdown, or model completion may contain prompt injections or host-escape attempts. Controls are enforced in runtime Go code outside model reasoning.

## Non-negotiable invariants

1. **Hook-free discovery & planning:** `init`, `validate`, and `plan` read files strictly in user-space Go without invoking Git hooks, smudge/clean filters, submodules, Makefiles, or package scripts.
2. **Hard filesystem & path boundaries:**
   - Candidate edits outside configured `writePaths` are rejected by `workspace.CollectDiff` before persistence or verification.
   - Protected paths (`.git`, `.github/workflows`, `.maintainer`) are unconditionally blocked even if a manifest attempts to list them in `writePaths`.
   - Case-collision checks block case-insensitive path smuggling against protected paths.
3. **Zero credential leakage into sandboxes:** GitHub tokens, App private keys, and personal `$HOME` directories (`~/.ssh`, `~/.git-credentials`, cloud keys, `~/.codex/auth.json`) are never bind-mounted or injected into agent or verifier containers.
4. **Automatic redaction:** Tokens, bearer headers, and PEM/secret patterns are redacted before writing SQLite audit events, logs, `evidence.json`, `report.md`, or exported bundles (`core.Redact`, `core.RedactEvidence`).
5. **Skill integrity pinning (`T22`):** Any `.maintainer/skills/` directory requires explicit operator approval (`maintainer memory approve-skill`), recording cryptographic file digests; if any file inside an approved skill changes later, task execution pauses (`skill_trust_failed`) before invoking any engine or reserving budget.
6. **Public vs trusted intake (`R05`–`R06`):** Public issues from non-trusted actors can never trigger implementation writes or PR branches unless explicitly promoted by a trusted principal (`trustedActors`) or trusted label (`maintainer:fix`).
