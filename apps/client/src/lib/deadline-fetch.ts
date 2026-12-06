type Fetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

/** A read that outlives the deadline is aborted, headers and body included, so whoever awaits it is released instead of waiting on a dead connection. */
export function deadlineFetch(ms: number, base: Fetch = (input, init) => fetch(input, init)): Fetch {
  return (input, init) => {
    const controller = new AbortController();
    const abort = () => controller.abort();
    AbortSignal.timeout(ms).addEventListener('abort', abort, { once: true });
    if (init?.signal?.aborted) {
      abort();
    } else {
      init?.signal?.addEventListener('abort', abort, { once: true });
    }
    return base(input, { ...init, signal: controller.signal });
  };
}

// Under the longest retry delay of an edit waiting for its values (30s), so a stalled read is retried rather than outlasting the backoff.
const REFETCH_DEADLINE = 15_000;

/** Bounds a collection's reads only inside `during`: a failed initial load is never retried, a refetch is. */
export function deadlineReads(ms = REFETCH_DEADLINE, base: Fetch = (input, init) => fetch(input, init)) {
  const bounded = deadlineFetch(ms, base);
  let running = 0;
  return {
    fetch: ((input, init) => (running > 0 ? bounded(input, init) : base(input, init))) as Fetch,
    async during<T>(read: () => Promise<T>): Promise<T> {
      running += 1;
      try {
        return await read();
      } finally {
        running -= 1;
      }
    },
  };
}
