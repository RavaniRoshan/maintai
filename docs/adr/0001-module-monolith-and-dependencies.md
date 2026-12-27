# ADR 0001: Modular Monolith in Go and Pinned Minimal Dependencies

- **Status:** Accepted
- **Date:** 2026-12-27
- **Deciders:** Solo founder / Principal implementation engineer

## Context
`Maintainer-Agents/02-technical-design.md` (§11–12) specifies a single Go binary (`cmd/maintainer`) structured as a modular monolith with unidirectional internal package boundaries (`core`, `state`, `policy`, `inventory`, `workspace`, `knowledge`, `engines`, `evidence`, `sources`, `delivery`, `runtime`, `control`). We need pinned, offline-friendly, permissively licensed dependencies compatible with Apache-2.0 candidacy and Linux amd64/arm64 builds.

## Decision
1. **Go toolchain:** Go 1.27.2 (`go 1.25` minimum target compatibility in `go.mod`, using `os.Root` / modern stdlib safety primitives where beneficial).
2. **YAML parsing:** `gopkg.in/yaml.v3` (`v3.0.1`, MIT/Apache-2.0) paired with explicit `yaml.Node` AST pre-validation to enforce §16 rules (single mapping document, no duplicate keys, no anchors/aliases, no custom tags, bounded byte size and nesting depth).
3. **JSON Schema validation:** `github.com/santhosh-tekuri/jsonschema/v6` (`v6.0.3`, Apache-2.0) validating directly against embedded/canonical Draft 2020-12 schemas in `contracts/` (kept byte-identical to `Maintainer-Agents/07-schemas.md`).
4. **SQLite persistence:** `modernc.org/sqlite` (`v1.60.1`, BSD-3-Clause, pure Go / CGo-free) so Linux amd64 and arm64 static/portable binaries work without CGo toolchain friction, enabling `PRAGMA foreign_keys = ON`, WAL mode, and `busy_timeout`.
5. **CLI routing:** Standard library `flag` + thin explicit command dispatcher in `internal/control` instead of Cobra, ensuring exact exit code mapping (`0, 2, 3, 4, 5, 6, 7`), clean `--json` stdout/stderr separation, and zero unexpected interactive prompts.
6. **Container/Sandbox CLI invocation:** Invoke `bwrap`, `podman`, or `docker` directly via `os/exec` with separate argv slices (never shell interpolation) rather than importing the full Docker Engine Go SDK and its transitive dependency tree.

## Consequences
- Minimal, auditable `go.mod` with pure-Go SQLite and permissive licenses.
- Strict compile-time isolation between modules enforced via Go's `internal/` package layout.
- Any runtime CLI flag differences between Docker, Podman, and Bubblewrap are isolated inside `internal/workspace`.
