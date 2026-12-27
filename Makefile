.PHONY: build build-arm64 test test-race test-e2e vet staticcheck validate-spec release-check clean

BINARY := bin/maintainer
ARM64_BINARY := bin/maintainer-linux-arm64
GO := go
PYTHON := $(shell python3 -c 'import yaml, jsonschema' 2>/dev/null && echo python3 || { /usr/bin/python3 -c 'import yaml, jsonschema' 2>/dev/null && echo /usr/bin/python3 || echo python3; })
VERSION ?= 0.1.0-dev
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X github.com/RavaniRoshan/maintai/internal/control.Version=$(VERSION) -X github.com/RavaniRoshan/maintai/internal/control.Commit=$(COMMIT)

build:
	@mkdir -p bin
	CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/maintainer

build-arm64:
	@mkdir -p bin
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -ldflags "$(LDFLAGS)" -o $(ARM64_BINARY) ./cmd/maintainer

release-check: build build-arm64 vet staticcheck test-race test-e2e validate-spec

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

test-e2e:
	$(GO) test -tags=integration -race ./tests/e2e/...

vet:
	$(GO) vet ./...

staticcheck:
	@if command -v staticcheck >/dev/null 2>&1; then \
		staticcheck ./...; \
	elif [ -x "$$(go env GOPATH)/bin/staticcheck" ]; then \
		"$$(go env GOPATH)/bin/staticcheck" ./...; \
	else \
		echo "staticcheck not installed"; exit 1; \
	fi

validate-spec:
	cd docs/spec && $(PYTHON) -c 'import re, pathlib; text = pathlib.Path("08-validation.md").read_text(); m = re.search(r"```python\n(.*?)\n```", text, re.S); exec(compile(m.group(1), "08-validation.md", "exec"), {"__name__": "__main__"})'

clean:
	rm -rf bin coverage.out
