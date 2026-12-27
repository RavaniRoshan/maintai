# Maintainer Agents

Open-source, self-hostable runtime that turns an authorized bug report into an independently verified pull request or local patch.

- **Specifications & Product Requirements:** [docs/spec/README.md](docs/spec/README.md)
- **Operating Guide:** [docs/OPERATING-GUIDE.md](docs/OPERATING-GUIDE.md)
- **Agent & Developer Guide:** [AGENTS.md](AGENTS.md)
- **Project Status & Roadmap:** [docs/PROJECT-STATUS.md](docs/PROJECT-STATUS.md), [docs/ROADMAP.md](docs/ROADMAP.md)
- **Architecture Decisions:** [docs/DECISIONS.md](docs/DECISIONS.md)

## Quick Development Commands

```sh
make build          # Build ./bin/maintainer
make test           # Run unit tests
make test-race      # Run unit tests with Go race detector
make test-e2e       # Run black-box & T01-T24 acceptance tests (-tags=integration)
make vet            # Run go vet ./...
make staticcheck    # Run staticcheck ./...
make validate-spec  # Validate embedded schemas/examples in docs/spec/
```

## License Note
License selection remains provisional (Apache-2.0 candidate per `docs/spec/01-product-requirements.md`).
