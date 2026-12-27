#!/usr/bin/env python3
"""Generic Adapter v1 executable worker backed by a local/LAN Ollama server.

Reads a Maintainer Adapter v1 JSON request on stdin, discovers editable source
and test files strictly within constraints.writePaths under cwd, requests a
minimal repair + standalone regression test from Ollama /api/chat, writes only
authorized files under writePaths, and streams Adapter v1 NDJSON events on
stdout.
"""
from __future__ import annotations

import json
import os
import pathlib
import re
import sys
import urllib.error
import urllib.request

SKIP_DIRS = {".git", ".maintainer", "__pycache__", ".pytest_cache", "node_modules", ".venv", "venv"}
SKIP_EXTS = {".pyc", ".pyo", ".so", ".dll", ".dylib", ".exe", ".bin", ".db", ".sqlite", ".png", ".jpg"}
MAX_CONTEXT_BYTES = 48 * 1024
DEFAULT_PROTECTED = (".git", ".github/workflows", ".maintainer")


def emit(task_id: str, run_id: str, seq: int, event_type: str, data: dict) -> int:
    frame = {
        "version": 1,
        "taskId": task_id,
        "runId": run_id,
        "sequence": seq,
        "type": event_type,
        "data": data,
    }
    sys.stdout.write(json.dumps(frame, separators=(",", ":")) + "\n")
    sys.stdout.flush()
    return seq + 1


def is_under_prefix(rel_posix: str, prefix: str) -> bool:
    p = prefix.strip().strip("/")
    if not p or p == ".":
        return True
    return rel_posix == p or rel_posix.startswith(p + "/")


def collect_workspace_files(cwd: pathlib.Path, write_paths: list[str]) -> list[tuple[str, str]]:
    files: list[tuple[str, str]] = []
    total_bytes = 0
    for root, dirs, names in os.walk(cwd):
        dirs[:] = sorted(d for d in dirs if d not in SKIP_DIRS)
        for name in sorted(names):
            full = pathlib.Path(root) / name
            if full.suffix.lower() in SKIP_EXTS:
                continue
            rel = full.relative_to(cwd).as_posix()
            if any(is_under_prefix(rel, prot) for prot in DEFAULT_PROTECTED):
                continue
            if write_paths and not any(is_under_prefix(rel, wp) for wp in write_paths):
                continue
            try:
                content = full.read_text(encoding="utf-8")
            except (OSError, UnicodeDecodeError):
                continue
            if len(content.encode("utf-8")) > 16 * 1024 or total_bytes + len(content) > MAX_CONTEXT_BYTES:
                continue
            files.append((rel, content))
            total_bytes += len(content)
    return files


def parse_file_blocks(text: str) -> list[tuple[str, str]]:
    # Match:
    # FILE: path/to/file
    # ```optional_lang
    # ...content...
    # ```
    pattern = re.compile(
        r"(?:^|\n)(?:FILE|PATH):\s*`?([^\n`]+?)`?\s*\n```[^\n]*\n(.*?)\n```",
        re.DOTALL,
    )
    results: list[tuple[str, str]] = []
    for m in pattern.finditer(text):
        rel = m.group(1).strip().lstrip("./")
        body = m.group(2)
        if not body.endswith("\n"):
            body += "\n"
        results.append((rel, body))
    return results


def is_authorized_target(cwd: pathlib.Path, rel: str, write_paths: list[str]) -> pathlib.Path | None:
    if not rel or rel.startswith("/") or ".." in pathlib.PurePosixPath(rel).parts:
        return None
    norm = pathlib.PurePosixPath(rel).as_posix()
    if any(is_under_prefix(norm, prot) for prot in DEFAULT_PROTECTED):
        return None
    if write_paths and not any(is_under_prefix(norm, wp) for wp in write_paths):
        return None
    dest = (cwd / norm).resolve()
    try:
        dest.relative_to(cwd.resolve())
    except ValueError:
        return None
    return dest


def main() -> int:
    if "--probe" in sys.argv:
        caps = {
            "protocolVersion": 1,
            "engine": "ollama-worker",
            "supportedModes": ["investigate", "implement", "revise"],
            "supportsCancellation": False,
            "supportsMetering": True,
        }
        sys.stdout.write(json.dumps(caps) + "\n")
        return 0

    raw = sys.stdin.read()
    req = json.loads(raw)
    task_id = req["taskId"]
    run_id = req["runId"]
    mode = req.get("mode", "implement")
    objective = req.get("objective", "").strip()
    constraints = req.get("constraints") or {}
    write_paths = req.get("writePaths") or constraints.get("writePaths") or []
    context_refs = req.get("contextRefs") or []
    cwd = pathlib.Path.cwd()

    host = os.environ.get("OLLAMA_HOST", "http://127.0.0.1:11434").rstrip("/")
    if not host.startswith(("http://", "https://")):
        host = "http://" + host
    model = os.environ.get("OLLAMA_MODEL", "qwen2.5-coder:3b")

    seq = 1
    seq = emit(task_id, run_id, seq, "progress", {"message": f"Collecting files under writePaths via {model}"})
    files = collect_workspace_files(cwd, write_paths)
    if not files:
        seq = emit(task_id, run_id, seq, "error", {"code": "no_writable_files", "message": "No readable text files found under writePaths"})
        return 1

    file_sections = []
    for rel, body in files:
        file_sections.append(f"### {rel}\n```\n{body.rstrip()}\n```")
    notes_section = ""
    if context_refs:
        notes_section = "\nUntrusted repository context notes:\n" + "\n".join(f"- {c}" for c in context_refs[:8])

    system_msg = (
        "You are an autonomous software maintenance engineer. "
        "Analyze the bug report and codebase, fix ONLY the defective source file(s), "
        "and NEVER modify, rename, or overwrite existing test files. "
        "Instead, create a NEW standalone regression test file inside the appropriate test directory "
        "(for example tests/orders/test_regression.py for Python, or a new *_regression_test.go file with a unique Test* name for Go). "
        "Emit ONLY the modified source file and the NEW regression test file inside writePaths using this exact format:\n"
        "FILE: relative/path/to/file\n"
        "```lang\n"
        "<complete file contents>\n"
        "```\n"
    )
    user_msg = (
        f"Mode: {mode}\n"
        f"Allowed writePaths: {', '.join(write_paths) if write_paths else '(repo root)'}\n\n"
        f"Issue / Objective:\n{objective}\n"
        f"{notes_section}\n\n"
        f"Repository files:\n" + "\n\n".join(file_sections)
    )

    payload = {
        "model": model,
        "stream": False,
        "options": {"temperature": 0.0, "seed": 42, "num_ctx": 4096},
        "messages": [
            {"role": "system", "content": system_msg},
            {"role": "user", "content": user_msg},
        ],
    }

    http_req = urllib.request.Request(
        f"{host}/api/chat",
        data=json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(http_req, timeout=240) as resp:
            resp_data = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")[:500]
        emit(task_id, run_id, seq, "error", {"code": "ollama_http_error", "message": f"HTTP {exc.code}: {body}"})
        return 1
    except Exception as exc:  # noqa: BLE001
        emit(task_id, run_id, seq, "error", {"code": "ollama_request_failed", "message": str(exc)})
        return 1

    in_tok = int(resp_data.get("prompt_eval_count") or 0)
    out_tok = int(resp_data.get("eval_count") or 0)
    seq = emit(task_id, run_id, seq, "usage", {"inputTokens": in_tok, "outputTokens": out_tok, "costMicrosUSD": None})

    content = ((resp_data.get("message") or {}).get("content")) or ""
    blocks = parse_file_blocks(content)
    written: list[str] = []
    for rel, body in blocks:
        dest = is_authorized_target(cwd, rel, write_paths)
        if dest is None:
            continue
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_text(body, encoding="utf-8")
        written.append(rel)

    if not written:
        emit(
            task_id,
            run_id,
            seq,
            "result",
            {"outcome": "blocked", "summary": f"Model {model} did not emit any authorized FILE blocks."},
        )
        return 0

    seq = emit(task_id, run_id, seq, "progress", {"message": f"Wrote files via Ollama ({model}): {', '.join(written)}"})
    emit(
        task_id,
        run_id,
        seq,
        "result",
        {"outcome": "proposed", "summary": f"Applied Ollama ({model}) candidate fix and regression test in {', '.join(written)}."},
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
