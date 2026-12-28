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
import shutil
import subprocess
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


_EXPLICIT_HEADER_RE = re.compile(
    r"^[#*>\-\s]*(?:FILE|PATH)\s*:\s*`?([^\n`*]+?)`?[*#\s]*$"
)
_HEADING_PATH_RE = re.compile(
    r"^#{1,6}\s+`?([A-Za-z0-9_.\-/]+/[A-Za-z0-9_.\-]+\.[A-Za-z0-9_]+|[A-Za-z0-9_.\-]+\.[A-Za-z0-9_]+)`?\s*$"
)
_TEST_FUNC_RE = re.compile(r"^\s*(?:async\s+)?def\s+(test_\w+)\b|^\s*func\s+(Test\w+)\b", re.MULTILINE)


def parse_file_blocks(text: str) -> list[tuple[str, str]]:
    """Extract (relative_path, content) blocks preceded by FILE:/PATH: or heading path headers."""
    pending_path: str | None = None
    in_fence = False
    buf: list[str] = []
    ordered: dict[str, str] = {}

    for line in text.splitlines():
        stripped = line.strip()
        if not in_fence:
            if stripped.startswith("```"):
                if pending_path:
                    in_fence = True
                    buf = []
                continue
            m = _EXPLICIT_HEADER_RE.match(stripped) or _HEADING_PATH_RE.match(stripped)
            if m:
                candidate = m.group(1).strip().strip("`").lstrip("./")
                if "/" in candidate or "." in candidate:
                    pending_path = candidate
                continue
            if stripped:
                # Clear stale path header if explanatory prose appears before a fence.
                pending_path = None
            continue

        if stripped == "```":
            in_fence = False
            if pending_path:
                body = "\n".join(buf)
                if not body.endswith("\n"):
                    body += "\n"
                ordered[pending_path] = body
            pending_path = None
            buf = []
        else:
            buf.append(line)

    return list(ordered.items())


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


def _is_test_filename(rel: str) -> bool:
    name = pathlib.PurePosixPath(rel).name
    return (
        name.startswith("test_")
        or name.endswith(("_test.py", "_test.go", ".test.js", ".test.ts", ".spec.js", ".spec.ts"))
    )


def _extract_test_names(content: str) -> set[str]:
    names: set[str] = set()
    for py_name, go_name in _TEST_FUNC_RE.findall(content):
        if py_name:
            names.add(py_name)
        if go_name:
            names.add(go_name)
    return names


def _regression_sibling_path(cwd: pathlib.Path, rel: str, taken: set[str]) -> str:
    p = pathlib.PurePosixPath(rel)
    parent = "" if str(p.parent) == "." else str(p.parent) + "/"
    stem, suffix = p.stem, p.suffix

    if suffix == ".py" and p.name.startswith("test_"):
        base_stem = f"test_{stem[5:]}_regression"
    elif stem.endswith("_test"):
        base_stem = f"{stem[:-5]}_regression_test"
    else:
        base_stem = f"{stem}_regression"

    for idx in range(1, 10):
        candidate_stem = base_stem if idx == 1 else f"{base_stem}_{idx}"
        candidate = f"{parent}{candidate_stem}{suffix}"
        if candidate not in taken and not (cwd / candidate).exists():
            return candidate
    return f"{parent}{base_stem}{suffix}"


def _redirect_if_drops_existing_tests(
    cwd: pathlib.Path,
    originals: dict[str, str],
    rel: str,
    body: str,
    write_paths: list[str],
    redirect_map: dict[str, str],
    taken: set[str],
) -> tuple[str, bool]:
    """Protect baseline test files from partial overwrites by routing new-only tests to a sibling file."""
    norm = pathlib.PurePosixPath(rel).as_posix()
    orig_body = originals.get(norm)
    if orig_body is None or not _is_test_filename(norm):
        return norm, True

    orig_tests = _extract_test_names(orig_body)
    if not orig_tests:
        return norm, True

    cand_tests = _extract_test_names(body)
    if orig_tests.issubset(cand_tests):
        return norm, True

    if not cand_tests:
        return norm, False

    if norm in redirect_map:
        return redirect_map[norm], True

    sibling = _regression_sibling_path(cwd, norm, taken)
    if is_authorized_target(cwd, sibling, write_paths) is None:
        return norm, False
    redirect_map[norm] = sibling
    return sibling, True


def _detect_test_command(cwd: pathlib.Path) -> list[str] | None:
    if (cwd / "pyproject.toml").exists() or any(cwd.glob("tests/**/*.py")):
        if shutil.which("pytest"):
            return ["pytest", "-q"]
    if (cwd / "go.mod").exists() and shutil.which("go"):
        return ["go", "test", "./..."]
    return None


def _run_local_tests(cwd: pathlib.Path, cmd: list[str], timeout_sec: int) -> tuple[bool, str]:
    env = os.environ.copy()
    if (cwd / "src").is_dir() and not env.get("PYTHONPATH"):
        env["PYTHONPATH"] = str(cwd / "src")
    try:
        proc = subprocess.run(
            cmd,
            cwd=str(cwd),
            env=env,
            capture_output=True,
            text=True,
            timeout=max(10, timeout_sec),
        )
    except subprocess.TimeoutExpired:
        return False, f"Command {' '.join(cmd)} timed out after {timeout_sec}s"
    except OSError as exc:
        return False, str(exc)
    out = (proc.stdout + "\n" + proc.stderr).strip()
    if len(out) > 3000:
        out = out[-3000:]
    return proc.returncode == 0, out


def _chat_once(
    host: str,
    model: str,
    messages: list[dict[str, str]],
    *,
    temperature: float = 0.0,
    seed: int = 42,
) -> dict:
    payload = {
        "model": model,
        "stream": False,
        "options": {"temperature": temperature, "seed": seed, "num_ctx": 4096},
        "messages": messages,
    }
    http_req = urllib.request.Request(
        f"{host}/api/chat",
        data=json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(http_req, timeout=240) as resp:
        return json.loads(resp.read().decode("utf-8"))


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
    limits = req.get("limits") or {}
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
        emit(task_id, run_id, seq, "error", {"code": "no_writable_files", "message": "No readable text files found under writePaths"})
        return 1

    originals = dict(files)
    file_sections = [f"### {rel}\n```\n{body.rstrip()}\n```" for rel, body in files]
    notes_section = ""
    if context_refs:
        notes_section = "\nContext refs: " + ", ".join(context_refs[:8]) + "\n"

    system_msg = (
        "You are an autonomous software maintenance engineer.\n"
        "First write `ROOT_CAUSE:` in 2 concise sentences explaining the exact bug in the source code and what line change fixes it.\n"
        "Then output:\n"
        "1. Each fixed source file inside writePaths with the bug corrected.\n"
        "2. ONE NEW standalone regression test file inside the test directory under writePaths (do NOT modify existing test files).\n"
        "Keep the new regression test minimal (one concise test function covering the reported scenario with consistent input sizes; avoid speculative extra cases).\n"
        "Begin every file block with the exact prefix `FILE:` followed by the relative path on its own line:\n"
        "FILE: relative/path/to/file\n"
        "```lang\n"
        "<complete file contents>\n"
        "```\n"
    )
    user_msg = (
        f"Mode: {mode}\n"
        f"Allowed writePaths: {', '.join(write_paths) if write_paths else '(repo root)'}\n\n"
        f"Issue / Objective:\n{objective}\n"
        f"{notes_section}\n"
        f"Repository files:\n" + "\n\n".join(file_sections)
    )
    messages: list[dict[str, str]] = [
        {"role": "system", "content": system_msg},
        {"role": "user", "content": user_msg},
    ]

    remaining_attempts = int(limits.get("remainingAttempts") or 2)
    remaining_seconds = int(limits.get("remainingSeconds") or 180)
    max_turns = min(max(remaining_attempts + 2, 3), 4)
    test_cmd = _detect_test_command(cwd) if mode in ("implement", "revise") else None

    written_set: set[str] = set()
    redirect_map: dict[str, str] = {}
    last_test_output = ""
    tests_passed = test_cmd is None or mode == "investigate"
    turn_messages = list(messages)
    for turn in range(1, max_turns + 1):
        temp = 0.0 if turn == 1 else min(0.6, 0.2 * (turn - 1))
        seed = 42 if turn == 1 else 42 + turn * 17
        try:
            resp_data = _chat_once(host, model, turn_messages, temperature=temp, seed=seed)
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
        for rel, body in blocks:
            target_rel, keep = _redirect_if_drops_existing_tests(
                cwd, originals, rel, body, write_paths, redirect_map, written_set
            )
            if not keep:
                continue
            dest = is_authorized_target(cwd, target_rel, write_paths)
            if dest is None:
                continue
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_text(body, encoding="utf-8")
            written_set.add(target_rel)

        changed_any = any((cwd / p).exists() and (cwd / p).read_text(encoding="utf-8") != originals.get(p) for p in written_set)
        if not changed_any:
            if turn < max_turns:
                turn_messages = list(messages) + [
                    {"role": "assistant", "content": content},
                    {
                        "role": "user",
                        "content": "No authorized file changes were detected. Fix the defective source file under writePaths and add a new regression test file using `FILE: path/to/file` blocks.",
                    },
                ]
                continue
            break

        if test_cmd is None or mode == "investigate":
            tests_passed = True
            break

        ok, test_out = _run_local_tests(cwd, test_cmd, min(45, max(15, remaining_seconds // 3)))
        last_test_output = test_out
        if ok:
            tests_passed = True
            break

        if turn < max_turns:
            seq = emit(task_id, run_id, seq, "progress", {"message": f"Turn {turn} self-check failed; requesting targeted repair via {model}"})
            current_files = "\n\n".join(
                f"FILE: {p}\n```\n{(cwd / p).read_text(encoding='utf-8').rstrip()}\n```"
                for p in sorted(written_set)
                if (cwd / p).exists()
            )
            failed_new_tests = [p for p in sorted(written_set) if p not in originals and p in test_out]
            test_hint = ""
            if failed_new_tests:
                test_hint = (
                    f"The failure occurred inside your newly created test file(s): {', '.join(failed_new_tests)}. "
                    "Verify every assertion line in the traceback against the exact fixture/input counts and arguments used in the test. "
                )
            turn_messages = list(messages) + [
                {"role": "assistant", "content": current_files or content},
                {
                    "role": "user",
                    "content": (
                        f"Running `{' '.join(test_cmd)}` failed with:\n{test_out}\n\n"
                        f"{test_hint}"
                        "Inspect BOTH the source implementation AND the failing test assertion/inputs so all tests pass. "
                        "Emit complete `FILE: relative/path/to/file` blocks using the exact paths above."
                    ),
                },
            ]

    written = sorted(p for p in written_set if (cwd / p).exists() and (cwd / p).read_text(encoding="utf-8") != originals.get(p))
    if not written or not tests_passed:
        summary = f"Model {model} could not produce a locally passing candidate."
        if not written:
            summary = f"Model {model} did not emit any authorized effective FILE changes."
        if last_test_output:
            summary += f" Last check: {last_test_output[:240]}"
        emit(task_id, run_id, seq, "result", {"outcome": "blocked", "summary": summary})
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
