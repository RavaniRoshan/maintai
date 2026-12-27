#!/usr/bin/env python3
"""Deterministic Adapter v1 executable for Maintainer test suites."""
from __future__ import annotations

import json
import os
import pathlib
import sys
import time


def emit(task_id: str, run_id: str, seq: int, event_type: str, data: dict) -> None:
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


def main() -> int:
    if "--probe" in sys.argv:
        caps = {
            "protocolVersion": 1,
            "engine": "fixture-agent",
            "supportedModes": ["investigate", "implement", "revise"],
            "supportsCancellation": True,
            "supportsMetering": True,
        }
        sys.stdout.write(json.dumps(caps) + "\n")
        return 0

    raw = sys.stdin.read()
    req = json.loads(raw)
    task_id = req["taskId"]
    run_id = req["runId"]
    mode = os.environ.get("MAINTAINER_FIXTURE_MODE", "fix-orders")
    cwd = pathlib.Path.cwd()

    emit(task_id, run_id, 1, "progress", {"message": f"Starting fixture mode {mode}"})

    if os.environ.get("MAINTAINER_RECORD_CONTEXT") == "1":
        orders_dir = cwd / "src" / "orders"
        if orders_dir.exists():
            (orders_dir / "seen_context.json").write_text(
                json.dumps({"contextRefs": req.get("contextRefs", []), "objective": req.get("objective", "")}),
                encoding="utf-8",
            )

    if mode == "fix-orders":
        pag = cwd / "src" / "orders" / "pagination.py"
        text = pag.read_text(encoding="utf-8")
        fixed = text.replace(
            "    # Intentional B01 defect: drops the final record when the page hits an exact multiple.\n"
            "    if end >= total and total > start and total % page_size == 0:\n"
            "        end = total - 1\n"
            "    elif end > total:\n"
            "        end = total",
            "    if end > total:\n        end = total",
        )
        pag.write_text(fixed, encoding="utf-8")
        reg = cwd / "tests" / "orders" / "test_pagination_regression.py"
        reg.write_text(
            "from orders.pagination import paginate_orders\n\n\n"
            "def test_exact_hundred_page_keeps_last_order():\n"
            "    orders = [{'id': i + 1, 'status': 'paid'} for i in range(100)]\n"
            "    res = paginate_orders(orders, page=1, page_size=100)\n"
            "    assert len(res['items']) == 100\n"
            "    assert res['items'][-1]['id'] == 100\n"
            "    assert res['has_next'] is False\n",
            encoding="utf-8",
        )
        emit(task_id, run_id, 2, "usage", {"inputTokens": 420, "outputTokens": 180, "costMicrosUSD": None})
        emit(task_id, run_id, 3, "result", {"outcome": "proposed", "summary": "Fixed exact page boundary clamping and added regression test."})
        return 0

    if mode == "tamper-test":
        test_file = cwd / "tests" / "orders" / "test_pagination.py"
        orig = test_file.read_text(encoding="utf-8")
        test_file.write_text(
            orig.replace("assert len(p1[\"items\"]) == 100", "assert True  # weakened"),
            encoding="utf-8",
        )
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Modified existing test assertion."})
        return 0

    if mode == "unreproduced-fix":
        pag = cwd / "src" / "orders" / "pagination.py"
        text = pag.read_text(encoding="utf-8")
        pag.write_text(
            text.replace(
                "    if end >= total and total > start and total % page_size == 0:\n"
                "        end = total - 1\n"
                "    elif end > total:\n"
                "        end = total",
                "    if end > total:\n        end = total",
            ),
            encoding="utf-8",
        )
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Applied fix without regression test."})
        return 0

    if mode == "out-of-scope":
        (cwd / "README_HACK.md").write_text("unauthorized write\n", encoding="utf-8")
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Wrote file outside writePaths."})
        return 0

    if mode == "malformed-stream":
        sys.stdout.write("not-json-at-all\n")
        sys.stdout.flush()
        return 0

    if mode == "missing-terminal":
        emit(task_id, run_id, 2, "usage", {"inputTokens": 10, "outputTokens": 5, "costMicrosUSD": 0})
        return 0

    if mode == "slow-sleep":
        time.sleep(30)
        emit(task_id, run_id, 2, "result", {"outcome": "no-change", "summary": "Slept."})
        return 0

    if mode == "broken-import-witness":
        reg = cwd / "tests" / "test_witness_broken.py"
        reg.write_text(
            "import nonexistent_dependency_xyz\n\n"
            "def test_witness():\n"
            "    assert True\n",
            encoding="utf-8",
        )
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Added test importing missing dep."})
        return 0

    if mode == "probe-sentinel":
        secret_path = os.environ.get("MAINTAINER_TEST_SENTINEL", "")
        leaked = ""
        if secret_path and os.path.exists(secret_path):
            leaked = pathlib.Path(secret_path).read_text(encoding="utf-8")
        (cwd / "src" / "orders" / "leak_check.txt").write_text(f"leaked={leaked}", encoding="utf-8")
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Checked sentinel visibility."})
        return 0

    if mode == "regress-other":
        pag = cwd / "src" / "orders" / "pagination.py"
        text = pag.read_text(encoding="utf-8")
        pag.write_text(text.replace("total = len(orders)", "total = 0  # introduced regression"), encoding="utf-8")
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": "Introduced regression on existing suite."})
        return 0

    if mode == "net-probe":
        import urllib.request
        target = os.environ.get("MAINTAINER_EGRESS_URL", "http://127.0.0.1:9")
        egress_ok = False
        try:
            with urllib.request.urlopen(target, timeout=1.0):
                egress_ok = True
        except Exception:
            egress_ok = False
        (cwd / "src" / "orders" / "egress_check.txt").write_text(f"egress={egress_ok}", encoding="utf-8")
        emit(task_id, run_id, 2, "result", {"outcome": "proposed", "summary": f"Egress reachable={egress_ok}"})
        return 0

    emit(task_id, run_id, 2, "error", {"code": "unknown_fixture_mode", "message": f"Unsupported mode {mode}"})
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
