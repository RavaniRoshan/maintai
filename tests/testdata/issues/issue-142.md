# Issue 142: Final page of exact 100 orders drops the last record

When `orders` contains an exact multiple of `page_size` items (for example, 100 orders with `page_size=100`, or 200 orders on page 2), `paginate_orders` returns 99 items instead of 100 and drops the final order record.

## Expected behavior
- `paginate_orders` with 100 orders, `page=1`, `page_size=100` returns all 100 items, ending with order ID 100, and `has_next` is `False`.
- Existing multi-page and validation behavior remains unchanged.
