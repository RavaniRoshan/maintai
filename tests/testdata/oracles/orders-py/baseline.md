# B01 Pilot Fixture & Direct-Agent Baseline Record

- **Fixture ID:** `orders-py` (`tests/testdata/fixtures/orders-py`)
- **Held-out Oracle:** `tests/testdata/oracles/orders-py/test_oracle_pagination.py` (never mounted in agent workspaces)
- **Canonical Issue:** `tests/testdata/issues/issue-142.md` (Issue 142: final order dropped on exact page multiples)
- **Allowed Write Paths:** `src/orders`, `tests/orders`

## Allowed Fix Scope
Modify `src/orders/pagination.py` to clamp `end = min(start + page_size, total)` without truncating `total - 1`, and add a regression test under `tests/orders/` covering exact page multiples.

## Direct-Agent Baseline Notes
- Controlled local fixture created for offline/disconnected validation because no external pilot GitHub repository was supplied in session 1.
- Baseline verification command: `pytest -q` (passes 3 baseline tests on frozen base, fails 3 held-out oracle assertions on frozen base).
- Live real-world paired pilot measurements remain open in `docs/spec/05-pilot-worksheet.md` until a consenting external repository and authorized model run are executed.
