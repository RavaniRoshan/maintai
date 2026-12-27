.PHONY: build test test-race test-e2e vet staticcheck validate-spec clean

BINARY := bin/maintainer
GO := go

build:
	@mkdir -p bin
	$(GO) build -o $(BINARY) ./cmd/maintainer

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
	cd Maintainer-Agents && python3 -c 'import re, pathlib; text = pathlib.Path("08-validation.md").read_text(); m = re.search(r"```python\n(.*?)\n```", text, re.S); exec(compile(m.group(1), "08-validation.md", "exec"), {"__name__": "__main__"})'

clean:
	rm -rf bin coverage.out
