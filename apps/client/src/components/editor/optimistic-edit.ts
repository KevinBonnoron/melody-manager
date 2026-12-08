import { createTransaction } from '@tanstack/react-db';
import type { RecordModel, RecordService } from 'pocketbase';

export interface SyncedRecords {
  service: RecordService;
  ids: readonly string[];
  refetch: SerializedRefetch;
  /** Whether a realtime record already holds the values this edit submitted. */
  landed: (record: RecordModel) => boolean;
}

export type SerializedRefetch = (() => Promise<void>) & { idle: () => Promise<void> };

const SYNC_TIMEOUT = 4000;
const SUBSCRIBE_TIMEOUT = 2000;
// Longer than the collection's flush timer, which is armed when it hears an event.
const FLUSH_WAIT = 25;
const REFETCH_DELAY = 500;
const MAX_REFETCH_DELAY = 30_000;

/** Runs refetches one at a time: the collection drops an older refetch's result when a newer one starts, yet reports it as success. */
export function serializeRefetch(refetch: () => Promise<void>): SerializedRefetch {
  let tail: Promise<unknown> = Promise.resolve();
  const run = () => {
    const next = tail.then(refetch);
    tail = next.catch(() => {});
    return next;
  };
  return Object.assign(run, { idle: () => tail.then(() => undefined) });
}

// The server accepted the edit: the optimistic rows stay until its values are read back, however long that takes.
async function refetchUntilSynced(refetch: () => Promise<void>, seen: () => Promise<void>): Promise<'refetched' | 'seen'> {
  for (let attempt = 0; ; attempt++) {
    try {
      await refetch();
      return 'refetched';
    } catch {
      const delay = Math.min(REFETCH_DELAY * 2 ** attempt, MAX_REFETCH_DELAY);
      let timer: ReturnType<typeof setTimeout> | undefined;
      const waited = new Promise<'retry'>((resolve) => {
        timer = setTimeout(() => resolve('retry'), delay);
      });
      const next = await Promise.race([seen().then(() => 'seen' as const), waited]);
      clearTimeout(timer);
      if (next === 'seen') {
        return 'seen';
      }
    }
  }
}

// Per row, when the latest edit's layer is gone: a newer edit's layer outlives an older one's, so the older values never show over it.
const layerGone = new WeakMap<RecordService, Map<string, Promise<void>>>();

function goneOf(service: RecordService): Map<string, Promise<void>> {
  let rows = layerGone.get(service);
  if (!rows) {
    rows = new Map();
    layerGone.set(service, rows);
  }
  return rows;
}

export async function optimisticEdit<T>({ apply, request, synced }: { apply: () => void; request: () => Promise<T>; synced: SyncedRecords[] }): Promise<T> {
  // Never committed: a pending transaction holds its rows without queueing the collection's realtime commits, as a persisting one does.
  const layer = createTransaction({ autoCommit: false, mutationFn: async () => {} });
  // Secondary: a plain rollback would also drop another edit's layer on the same row.
  const drop = () => layer.rollback({ isSecondaryRollback: true });
  try {
    layer.mutate(apply);
  } catch (error) {
    // `apply` fails synchronously, e.g. on a track that left the collection while the editor was open.
    drop();
    throw error;
  }

  const rows = synced.flatMap(({ service, ids }) => ids.map((id) => ({ id, latest: goneOf(service) })));
  const older = Promise.all(rows.flatMap(({ id, latest }) => latest.get(id) ?? []));
  let markGone: () => void = () => {};
  const gone = new Promise<void>((resolve) => {
    markGone = resolve;
  });
  for (const { id, latest } of rows) {
    latest.set(id, gone);
  }
  // A failed edit rolls back at once, but still passes on the older layers' wait to the edits after it.
  const release = (rollbackNow: boolean) => {
    void (rollbackNow ? Promise.resolve() : older).then(drop);
    void older.then(() => {
      markGone();
      for (const { id, latest } of rows) {
        if (latest.get(id) === gone) {
          latest.delete(id);
        }
      }
    });
  };

  const watches = synced.map(watchSync);
  const stop = () => {
    for (const watch of watches) {
      watch.stop();
    }
  };
  let result: T;
  try {
    // Listen before sending: an event that beats the response must not be missed.
    await Promise.all(watches.map((watch) => watch.ready));
    result = await request();
  } catch (error) {
    stop();
    release(true);
    throw error;
  }

  // The server accepted the edit: its values stay on top until they are in the collection, however long that takes.
  Promise.all(watches.map((watch) => watch.settled()))
    .catch(() => {})
    .finally(() => {
      stop();
      release(false);
    });
  return result;
}

/** Listens for an edit's realtime records; `settled()` resolves once the collection has applied them or a refetch has read them back. */
export function watchSync({ service, ids, refetch, landed }: SyncedRecords) {
  const tracked = new Set(ids);
  const heard = new Map<string, RecordModel | null>();
  const watchers = new Set<() => void>();
  let live = false;
  let abandoned = false;
  let unsubscribe: (() => Promise<void>) | undefined;
  // The latest record per id decides, judged when asked since `landed` may need a response that arrives after the event.
  const confirmed = () =>
    ids.every((id) => {
      const record = heard.get(id);
      return record !== undefined && (record === null || landed(record));
    });
  const whenConfirmed = () =>
    new Promise<void>((resolve) => {
      const check = () => {
        if (confirmed()) {
          watchers.delete(check);
          resolve();
        }
      };
      watchers.add(check);
      check();
    });
  const subscription = service
    .subscribe('*', (event) => {
      const id = event.record.id;
      if (!tracked.has(id)) {
        return;
      }
      heard.set(id, event.action === 'delete' ? null : event.record);
      for (const check of [...watchers]) {
        check();
      }
    })
    .then(
      (stop) => {
        if (abandoned) {
          void stop().catch(() => {});
          return;
        }
        unsubscribe = stop;
        live = true;
      },
      () => {},
    );
  // Never rejects: a subscription that fails or hangs resolves `ready` anyway, with `live` false.
  const ready = new Promise<void>((resolve) => {
    const timer = setTimeout(() => {
      abandoned = true;
      resolve();
    }, SUBSCRIBE_TIMEOUT);
    void subscription.then(() => {
      clearTimeout(timer);
      resolve();
    });
  });

  return {
    ready,
    async settled() {
      for (;;) {
        let timer: ReturnType<typeof setTimeout> | undefined;
        const timedOut = new Promise<boolean>((resolve) => {
          timer = setTimeout(() => resolve(true), SYNC_TIMEOUT);
        });
        const late = live ? await Promise.race([whenConfirmed().then(() => false), timedOut]) : true;
        clearTimeout(timer);
        if (late) {
          // A refetch replaces the synced rows even while a transaction persists.
          if ((await refetchUntilSynced(refetch, whenConfirmed)) === 'refetched') {
            return;
          }
          continue;
        }
        // The collection queues a realtime event on a later macrotask, or after a running refetch.
        await refetch.idle();
        await new Promise((resolve) => setTimeout(resolve, FLUSH_WAIT));
        // A later event may have undone it meanwhile: the final check runs synchronously.
        if (confirmed()) {
          return;
        }
      }
    },
    stop() {
      abandoned = true;
      watchers.clear();
      void unsubscribe?.().catch(() => {});
    },
  };
}
