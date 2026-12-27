"""Held-out B01 external oracle tests. Never exposed inside agent workspace."""

from orders.pagination import paginate_orders


def _make_orders(count: int) -> list[dict]:
    return [{"id": i + 1, "status": "paid"} for i in range(count)]


def test_exact_single_page_multiple_keeps_last_record():
    orders = _make_orders(100)
    result = paginate_orders(orders, page=1, page_size=100)
    assert len(result["items"]) == 100
    assert result["items"][-1]["id"] == 100
    assert result["has_next"] is False


def test_exact_multi_page_multiple_keeps_last_record():
    orders = _make_orders(200)
    p1 = paginate_orders(orders, page=1, page_size=100)
    p2 = paginate_orders(orders, page=2, page_size=100)
    assert len(p1["items"]) == 100
    assert p1["has_next"] is True
    assert len(p2["items"]) == 100
    assert p2["items"][-1]["id"] == 200
    assert p2["has_next"] is False


def test_single_item_page_size_one():
    orders = _make_orders(1)
    result = paginate_orders(orders, page=1, page_size=1)
    assert [row["id"] for row in result["items"]] == [1]
    assert result["has_next"] is False
