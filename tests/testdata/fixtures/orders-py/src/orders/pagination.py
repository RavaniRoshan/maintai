"""Order pagination logic with an off-by-one bug on exact page multiples."""

from __future__ import annotations


def paginate_orders(orders: list[dict], page: int, page_size: int = 100) -> dict:
    """Return a single page of orders plus pagination metadata."""
    if page < 1:
        raise ValueError("page must be >= 1")
    if page_size < 1:
        raise ValueError("page_size must be >= 1")

    total = len(orders)
    start = (page - 1) * page_size
    end = start + page_size

    # Intentional B01 defect: drops the final record when the page hits an exact multiple.
    if end >= total and total > start and total % page_size == 0:
        end = total - 1
    elif end > total:
        end = total

    items = orders[start:end]
    return {
        "items": items,
        "page": page,
        "page_size": page_size,
        "total": total,
        "has_next": start + page_size < total,
    }
