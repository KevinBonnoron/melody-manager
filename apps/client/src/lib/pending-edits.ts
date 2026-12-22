/**
 * pendingEdits holds the changes shown before the server took them. Laid over
 * whatever the server last said, they keep a later change on screen while the
 * answer to an earlier one, or the record read meanwhile, lands under it.
 */
export function pendingEdits<T>() {
  let edits: ((value: T) => T)[] = [];
  return {
    /** add lays an edit over what comes next, and returns what takes it off. */
    add(edit: (value: T) => T): () => void {
      edits = [...edits, edit];
      return () => {
        edits = edits.filter((held) => held !== edit);
      };
    },
    over(value: T): T {
      return edits.reduce((shown, edit) => edit(shown), value);
    },
  };
}
