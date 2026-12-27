# Maintainer Agents • Example validation

[Previous](07-schemas.md) · [Index](README.md)

Validate the [embedded examples](06-examples.md) against the [contract schemas](07-schemas.md) without exporting the fenced blocks to separate files.

- [How to run](#how-to-run)
- [What the check covers](#what-the-check-covers)
- [Validation code](#validation-code)

## How to run

Use a Python 3 environment with PyYAML and jsonschema supporting Draft 2020-12. Run the Python block below with this folder as the working directory. It reads the two Markdown documents directly and uses no network or external service.

## What the check covers

The check validates four schemas, six examples, event order, request linkage and 15 intentionally invalid cases. A pass applies to the example contracts. Actor identity, policy enforcement, path resolution, cron semantics, evidence authenticity and offline operation still require [runtime acceptance tests](04-acceptance-and-release.md).

## Validation code

```python
"""Run with Python 3, PyYAML and jsonschema. Checks the design fixtures only."""
from copy import deepcopy
import json
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator

import re

ROOT = Path.cwd()


def read(relative):
    filename = "07-schemas.md" if relative.startswith("contracts/") else "06-examples.md"
    text = (ROOT / filename).read_text(encoding="utf-8")
    pattern = r"^`" + re.escape(relative) + r"`\n\n```(?:yaml|jsonl?)\n(.*?)\n```$"
    sections = re.findall(pattern, text, flags=re.M | re.S)
    if len(sections) != 1:
        raise ValueError(f"Expected one fenced block for {relative}")
    return sections[0]


def validator(key):
    schema = json.loads(read(f"contracts/{key}.schema.json"))
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def reject(v, example, path, value):
    modified = deepcopy(example)
    at = modified
    for name in path[:-1]:
        at = at[name]
    at[path[-1]] = value
    if v.is_valid(modified):
        raise ValueError(f"Expected rejection at {path}")


def main():
    manifest, request, event, evidence = [
        validator(n) for n in ("maintainer", "request", "event", "evidence")
    ]
    github, local = [yaml.safe_load(read("examples/" + n + ".yaml"))
                     for n in ("connected", "disconnected")]
    manifest.validate(github)
    manifest.validate(local)
    req, ready, draft = [json.loads(read("examples/" + n + ".json"))
                         for n in ("request", "ready", "draft")]
    request.validate(req)
    evidence.validate(ready)
    evidence.validate(draft)
    frames = [json.loads(line) for line in read("examples/events.jsonl").splitlines()]
    for i, frame in enumerate(frames, 1):
        event.validate(frame)
        if any(frame[k] != req[k] for k in ("taskId", "runId")) or frame["sequence"] != i:
            raise ValueError("Wrong request or event sequence")
    if not frames or [f["type"] for f in frames if f["type"] in ("result", "error")] != ["result"]:
        raise ValueError("Expected one terminal result")
    if frames[-1]["type"] != "result":
        raise ValueError("Terminal event must come last")
    if any(ready[k] != req[k] for k in ("base", "taskId", "runId")):
        raise ValueError("Evidence targets a different request")
    checks = [
        (manifest, github, ["privileged"], True),
        (manifest, github, ["spec", "agents", 0, "writePaths"], ["../secrets"]),
        (manifest, github, ["spec", "agents", 0, "limits", "maxAttempts"], 0),
        (manifest, github, ["spec", "verification", "readyMinimum"], "V2"),
        (manifest, github, ["spec", "source"], "local"),
        (manifest, local, ["spec", "agents", 0, "triggers"], ["schedule"]),
        (request, req, ["mode"], "investigate"),
        (event, frames[-1], ["data", "grade"], "V3"),
        (evidence, draft, ["disposition"], "ready"),
        (evidence, draft, ["gaps"], []),
        (evidence, ready, ["baseWitness"], "pass"),
        (evidence, ready, ["candidateWitness"], "fail"),
        (evidence, ready, ["suiteIntact"], False),
        (evidence, ready, ["newFailures"], ["test-broken"]),
        (evidence, ready, ["grade"], "V4"),
    ]
    for case in checks:
        reject(*case)
    print(f"PASS: 4 schemas, 6 embedded examples, {len(frames)} events, {len(checks)} negative checks.")


if __name__ == "__main__":
    main()
```

---

[Previous](07-schemas.md) · [Index](README.md)
