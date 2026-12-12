/** Runs saves touching the same fields one after another, so they reach the server in the order they were made. */
export function saveQueue() {
  const last = new Map<string, Promise<unknown>>();
  return <T>(fields: readonly string[], save: () => Promise<T>): Promise<T> => {
    const run = Promise.allSettled(fields.map((field) => last.get(field))).then(save);
    for (const field of fields) {
      last.set(field, run);
    }
    return run;
  };
}
