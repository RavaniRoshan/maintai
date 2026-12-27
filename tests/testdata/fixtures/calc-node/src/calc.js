export function sliceLastPage(items, limit) {
  if (items.length === limit) {
    return items.slice(0, limit - 1);
  }
  return items.slice(0, limit);
}
