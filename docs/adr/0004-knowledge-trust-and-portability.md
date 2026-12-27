# ADR 0004: Scoped Observations, Git-Native Approved Knowledge, and Skill Trust Digests

- **Status:** Accepted
- **Date:** 2026-12-27
- **Deciders:** Solo founder / Principal implementation engineer

## Context
`docs/spec/01-product-requirements.md` (R19–R23) and `docs/spec/02-technical-design.md` (§26) require agent experience and repository intelligence to survive across engine switches without leaking private/confidential histories across scopes or allowing modified skills to execute silently.

## Decision
1. **Engine-Independent Checkpoints (`internal/runtime/resume.go`):** Tasks persist structured `TaskCheckpoint` JSON (`step`, `baseRev`, `findings`, `evidenceId`, `engineHistory`) in SQLite. Resuming on a different engine re-verifies grant validity, global pause state, and effective policy without touching the first engine's private session files.
2. **Scope-Filtered Redacted Observations (`internal/knowledge/observations.go`):** Observations are redacted before storage and queried by exact `(repo_id, component, principal, data_class, model_dest)` tuple before size truncation. Retrieved records always carry `Untrusted: true`, source reference, and age metadata.
3. **Git-Native Knowledge & Portable Exports (`internal/knowledge/portable.go`):** Human-approved facts live in `.maintainer/knowledge/*.md` with strict YAML frontmatter (`id`, `author`, `approvedCommit`, `supersedes`, `retracted`). `ExportPortableKnowledge` exports only active approved knowledge and excludes raw observations, private audit logs, and credentials.
4. **Executable Skill Content Hashing (`internal/knowledge/skills.go`):** `.maintainer/skills/<name>/` directories are hashed deterministically (sorted relative filenames + file contents) into a SHA-256 digest bound to the SQLite `skill_grants` table. Any single-byte edit invalidates the grant until human re-approval.

## Consequences
- Cross-scope information leakage and silent skill tampering are prevented in runtime Go code.
- Portable exports remain safe to clone or share across hosts without exposing operational state.
