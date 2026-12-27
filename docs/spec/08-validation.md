# Maintainer Agents • Example validation

[Previous](07-schemas.md) · [Index](README.md)

Validate the [embedded examples](06-examples.md) against the [contract schemas](07-schemas.md) without exporting the fenced blocks to separate files.

- [How to run](#how-to-run)
- [What the check covers](#what-the-check-covers)
- [Validation code](#validation-code)

## How to run

Use a Python 3 environment with PyYAML and jsonschema supporting Draft 2020-12. Run the Python block below with this folder as the working directory. It reads the two Markdown documents directly and uses no network or external service.

## What the check covers

The check validates five schemas, eleven examples, event order, request linkage and negative cases. Routing fixtures also check local references, endpoint shape and escalation cycles. A pass applies to the example contracts. Actor identity, policy enforcement, path resolution, cron semantics, evidence authenticity and offline operation still require [runtime acceptance tests](04-acceptance-and-release.md).

## Validation code

```python
"""Run with Python 3, PyYAML and jsonschema. Checks the design fixtures only."""
from copy import deepcopy
import json
from pathlib import Path
from urllib.parse import urlsplit

import yaml
from jsonschema import Draft202012Validator, FormatChecker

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
    return Draft202012Validator(schema, format_checker=FormatChecker())


def reject(v, example, path, value):
    modified = deepcopy(example)
    at = modified
    for name in path[:-1]:
        at = at[name]
    at[path[-1]] = value
    if v.is_valid(modified):
        raise ValueError(f"Expected rejection at {path}")


def validate_routing(v, config):
    v.validate(config)
    providers = config["providers"]
    models = config["models"]
    profiles = config["profiles"]
    routing = config["routing"]
    privacy = config["privacy"]
    restrictions = [privacy] + [scope["privacy"] for scope in config.get("scopes", [])
                                if "privacy" in scope]
    for restriction in restrictions:
        if set(restriction["allowedProviders"]) - providers.keys():
            raise ValueError("Unknown allowed provider")
        if restriction.get("allowCloudEscalation") and not restriction.get("allowCloud"):
            raise ValueError("Cloud escalation requires cloud permission")
    for provider in providers.values():
        endpoint = urlsplit(provider["endpointURL"])
        if endpoint.scheme not in ("http", "https") or not endpoint.hostname:
            raise ValueError("Expected an HTTP inference endpoint")
        if endpoint.username is not None or endpoint.password is not None or endpoint.fragment:
            raise ValueError("Endpoint must exclude inline credentials and fragments")
        if provider["destination"] == "local" and endpoint.hostname not in ("127.0.0.1", "::1"):
            raise ValueError("Local HTTP endpoints must use numeric loopback")
    if any(model["provider"] not in providers for model in models.values()):
        raise ValueError("Unknown model provider")
    if any(name not in models for profile in profiles.values() for name in profile):
        raise ValueError("Unknown model in profile")
    selected = {routing["defaultProfile"], *(r["profile"] for r in routing.get("rules", []))}
    graph = {profile: set() for profile in profiles}
    for tier in routing.get("escalation", {}).get("tiers", []):
        source, target = tier["fromProfile"], tier["profile"]
        selected.update((source, target))
        if source in graph:
            graph[source].add(target)
    if selected - profiles.keys():
        raise ValueError("Unknown routing profile")
    pending = set()
    visited = set()

    def visit(profile):
        if profile in pending:
            raise ValueError("Cyclic escalation profiles")
        if profile in visited:
            return
        pending.add(profile)
        for target in graph[profile]:
            visit(target)
        pending.remove(profile)
        visited.add(profile)

    for profile in graph:
        visit(profile)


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
    if (ROOT.parent.parent / "contracts/model-routing.schema.json").read_text().strip() != read(
        "contracts/model-routing.schema.json"
    ).strip():
        raise ValueError("Embedded routing schema differs from its documented contract")
    routing = validator("model-routing")
    names = ("cost-conscious", "separate-review", "offline-spark", "hybrid", "enterprise-private")
    configs = [yaml.safe_load(read(f"examples/routing/{name}.yaml")) for name in names]
    for config in configs:
        validate_routing(routing, config)
    route_checks = [
        (["routing", "defaultProfile"], "missing-profile", "Unknown routing profile"),
        (["models", "economical", "provider"], "missing-provider", "Unknown model provider"),
        (["profiles", "default"], ["missing-model"], "Unknown model in profile"),
        (["routing", "escalation", "tiers", 0, "profile"], "default", "Cyclic escalation profiles"),
        (["privacy", "allowCloud"], False, "Cloud escalation requires cloud permission"),
        (["providers", "hosted", "endpointURL"], "https://user:pass@inference.example/v1",
         "Endpoint must exclude inline credentials"),
    ]
    for path, value, expected in route_checks:
        modified = deepcopy(configs[0])
        at = modified
        for key in path[:-1]:
            at = at[key]
        at[path[-1]] = value
        try:
            validate_routing(routing, modified)
        except ValueError as error:
            if expected not in str(error):
                raise
        else:
            raise ValueError(f"Expected routing rejection at {path}")
    reject(routing, configs[0], ["routing", "escalation", "maxTotalAttempts"], 0)
    reject(routing, configs[0], ["models", "economical", "apiKey"], "inline-secret")
    negatives = len(checks) + len(route_checks) + 2
    print(f"PASS: 5 schemas, {6 + len(configs)} embedded examples, {len(frames)} events, {negatives} negative checks.")


if __name__ == "__main__":
    main()
```

---

[Previous](07-schemas.md) · [Index](README.md)
