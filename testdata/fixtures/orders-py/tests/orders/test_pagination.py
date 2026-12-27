import pytest

from orders.pagination import paginate_orders


def _make_orders(count: int) -> list[dict]:
    return [{"id": i + 1, "status": "paid"} for i in range(count)]


def test_empty_orders():
    result = paginate_orders([], page=1, page_size=100)
    assert result["items"] == []
    assert result["total"] == 0
    assert result["has_next"] is False


def test_non_multiple_pages():
    orders = _make_orders(250)
    p1 = paginate_orders(orders, page=1, page_size=100)
    p2 = paginate_orders(orders, page=2, page_size=100)
    p3 = paginate_orders(orders, page=3, page_size=100)

    assert len(p1["items"]) == 100
    assert p1["has_next"] is True
    assert len(p2["items"]) == 100
    assert p2["has_next"] is True
    assert len(p3["items"]) == 50
    assert p3["items"][-1]["id"] == 250
    assert p3["has_next"] is False


def test_invalid_arguments():
    with pytest.raises(ValueError):
        paginate_orders([], page=0, page_size=100)
    with pytest.raises(ValueError):
        paginate_orders([], page=1, page_size=0)
