export type Common<T> = { mixed: false; value: T } | { mixed: true };

/** An absent value counts as one value: records that all lack it share "empty", records where only some have it are mixed. */
export function commonValue<T>(values: readonly T[], equals: (a: T, b: T) => boolean = Object.is): Common<T | undefined> {
  if (values.length === 0) {
    return { mixed: false, value: undefined };
  }

  const [first, ...rest] = values;
  return rest.every((value) => equals(first, value)) ? { mixed: false, value: first } : { mixed: true };
}

export const sameList = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((item, index) => item === b[index]);

export const sameSet = (a: readonly string[], b: readonly string[]) => a.length === b.length && new Set([...a, ...b]).size === a.length;

/** Whether the index holds every genre these tracks reference; a genre edit built on a partial index would drop the rest. */
export function genresResolved(tracks: readonly { genres?: readonly string[] }[], index: ReadonlyMap<string, unknown>): boolean {
  return tracks.every((track) => (track.genres ?? []).every((id) => index.has(id)));
}

export function moveItem<T>(list: readonly T[], index: number, delta: number): T[] {
  const target = index + delta;
  if (index < 0 || index >= list.length || target < 0 || target >= list.length) {
    return [...list];
  }

  const next = [...list];
  const [item] = next.splice(index, 1);
  next.splice(target, 0, item);
  return next;
}
