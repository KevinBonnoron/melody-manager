export function rangeBetween(order: readonly string[], anchor: string | null, target: string): string[] {
  const to = order.indexOf(target);
  const from = anchor === null ? -1 : order.indexOf(anchor);
  if (to === -1 || from === -1) {
    return [target];
  }

  return order.slice(Math.min(from, to), Math.max(from, to) + 1);
}

export function withIds(ids: readonly string[], added: readonly string[]): string[] {
  const seen = new Set(ids);
  return [...ids, ...added.filter((id) => !seen.has(id) && seen.add(id))];
}

export function toggleId(ids: readonly string[], id: string): string[] {
  return ids.includes(id) ? ids.filter((current) => current !== id) : [...ids, id];
}
