---
title: Local Ollama Inference in bwrap
description: Configure examples/adapters/ollama-worker.py with local Ollama (qwen2.5-coder:3b) inside an isolated bubblewrap sandbox.
---

Maintainer Agents supports local or LAN inference via Adapter v1 executable workers or the OpenAI-compatible routing adapter without sending repository code to cloud APIs.

## Prerequisites

1. Local Ollama running on loopback (`http://127.0.0.1:11434`) with a pulled coding model such as `qwen2.5-coder:3b`.
2. Bubblewrap (`bwrap`) installed on Linux.

## Adapter v1 worker (`examples/adapters/ollama-worker.py`)

The bundled Python adapter:

- Reads editable text files strictly inside `constraints.writePaths` (ignoring `.git`, `.github/workflows`, `.maintainer`).
- Prompts `/api/chat` for a concise `ROOT_CAUSE:` diagnosis, fixed source file(s), and a standalone regression test file.
- Protects baseline test files from accidental partial overwrites by routing new-only regression tests to a sibling test file (`*_regression.py` / `*_regression_test.go`).
- Runs local self-checks (`pytest -q` / `go test ./...`) across up to 3 repair turns inside the sandbox before returning `"outcome": "proposed"`.

## Operator configuration snippet

```yaml
engines:
  ollama-worker:
    adapterType: executable
    command: ["python3", "/abs/path/to/examples/adapters/ollama-worker.py"]
    sandbox: bwrap
    networkPolicy: allow-broker
    modelDestination: local-only
    endpointURL: "http://127.0.0.1:11434/api/tags"
    env:
      OLLAMA_HOST: "http://127.0.0.1:11434"
      OLLAMA_MODEL: "qwen2.5-coder:3b"
```

:::note[Verifier isolation stays `network=none`]
Even when the agent worker uses `networkPolicy: allow-broker` to reach loopback Ollama (`127.0.0.1:11434`), independent verification (`B`, `B+T`, `B+P+T`) always executes under `--unshare-net` / `--network=none`.
:::

## Run the live verification test

```sh
go test -tags=integration -count=1 -v ./tests/e2e -run '^TestLiveOllamaAdapterV1OrdersPyV3AndHeldOutOracle$'
```

You can also verify `codex-cli --oss --local-provider ollama` inside `bwrap`:

```sh
go test -tags=integration -count=1 -v ./tests/e2e -run '^TestLiveCodexCLIWithOllamaInBwrap$'
```
