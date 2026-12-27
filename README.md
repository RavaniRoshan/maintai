# Maintainer Agents

Open-source, self-hostable runtime that turns an authorized bug report into an independently verified pull request or local patch.

- **Specifications & Product Requirements:** [docs/spec/README.md](docs/spec/README.md)
- **Operating Guide:** [docs/OPERATING-GUIDE.md](docs/OPERATING-GUIDE.md)
- **Agent & Developer Guide:** [AGENTS.md](AGENTS.md)
- **Project Status & Roadmap:** [docs/PROJECT-STATUS.md](docs/PROJECT-STATUS.md), [docs/ROADMAP.md](docs/ROADMAP.md)
- **Architecture Decisions:** [docs/DECISIONS.md](docs/DECISIONS.md)

## Quick Development Commands

```sh
make build          # Build static ./bin/maintainer (linux/amd64)
make build-arm64    # Cross-compile static ./bin/maintainer-linux-arm64 (linux/arm64)
make test           # Run unit tests
make test-race      # Run unit tests with Go race detector
make test-e2e       # Run black-box, T01-T24 & §34 release-blocker suite (-tags=integration)
make vet            # Run go vet ./...
make staticcheck    # Run staticcheck ./...
make validate-spec  # Validate embedded schemas/examples in docs/spec/
make release-check  # Run full build + arm64 cross-build + lint + race + e2e + spec checks
```

## Packaging & License
- **License:** Apache-2.0 ([LICENSE](LICENSE)) and verified dependency inventory ([THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md))
- **Container Image:** Reproducible multi-stage [Containerfile](Containerfile) (`linux/amd64`, `linux/arm64`)
- **CI:** [.github/workflows/ci.yml](.github/workflows/ci.yml)
