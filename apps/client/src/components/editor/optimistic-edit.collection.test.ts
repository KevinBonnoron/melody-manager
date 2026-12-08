import { createCollection, createTransaction } from '@tanstack/react-db';
import type { RecordModel, RecordService } from 'pocketbase';
import { pocketbaseCollectionOptions } from 'pocketbase-db-collection';
import { deadlineReads } from '@/lib/deadline-fetch';
import { optimisticEdit, serializeRefetch } from './optimistic-edit';
import { describe, expect, it } from 'bun:test';

interface Row {
  id: string;
  title: string;
}

type Listener = (event: { action: string; record: Row }) => void;

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

// Stands in for PocketBase: the collection subscribes first, as in the app, so it hears an event before the edit's own listener.
async function liveCollection({ initialReadMs = 0 } = {}) {
  const server = new Map<string, Row>([
    ['a', { id: 'a', title: 'Old' }],
    ['b', { id: 'b', title: 'Other' }],
  ]);
  const listeners: Listener[] = [];
  let fetches = 0;
  let stalled = false;
  let realtimeUp = true;
  let readMs = initialReadMs;
  // The network: a stalled read never answers and only ends when aborted; otherwise it answers after `readMs`.
  const network = (_input: RequestInfo | URL, init?: RequestInit) =>
    new Promise<Response>((resolve, reject) => {
      if (stalled) {
        init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
      } else {
        setTimeout(() => resolve(new Response()), readMs);
      }
    });
  const reads = deadlineReads(50, network);
  const service = {
    subscribe: async (_topic: string, listener: Listener) => {
      if (!realtimeUp) {
        throw new Error('realtime down');
      }
      listeners.push(listener);
      return async () => {};
    },
    getFullList: async (options: { fetch: (input: string) => Promise<Response> }) => {
      fetches += 1;
      await options.fetch('/list');
      return [...server.values()].map((row) => ({ ...row }));
    },
  } as unknown as RecordService<Row>;
  const collection = createCollection(pocketbaseCollectionOptions({ recordService: service, options: { fetch: reads.fetch } }));
  await collection.preload();
  readMs = 0;
  const store = (title: string) => server.set('a', { id: 'a', title });
  const notify = (title: string) => {
    for (const listener of listeners) {
      listener({ action: 'update', record: { id: 'a', title } });
    }
  };
  const emit = (title: string) => {
    store(title);
    notify(title);
  };
  const emitOther = (title: string) => {
    server.set('b', { id: 'b', title });
    for (const listener of listeners) {
      listener({ action: 'update', record: { id: 'b', title } });
    }
  };
  const titles: string[] = [];
  collection.subscribeChanges((changes) => {
    for (const change of changes) {
      titles.push(change.value.title);
    }
  });
  const edit = (request: () => Promise<unknown>, watching: RecordService = service as unknown as RecordService, title = 'New') =>
    optimisticEdit({
      apply: () =>
        collection.update('a', (row) => {
          row.title = title;
        }),
      request,
      synced: [{ service: watching, ids: ['a'], refetch: serializeRefetch(() => reads.during(collection.utils.refetch)), landed: (record: RecordModel) => record.title === title }],
    });
  return {
    collection,
    emit,
    notify,
    emitOther,
    store,
    edit,
    titles,
    fetches: () => fetches,
    stall: (value: boolean) => {
      stalled = value;
    },
    realtime: (value: boolean) => {
      realtimeUp = value;
    },
  };
}

describe('TanStack DB sync commits', () => {
  it('holds realtime rows back while a transaction persists, even for another row', async () => {
    const { collection, emitOther } = await liveCollection();
    let release: () => void = () => {};
    const transaction = createTransaction({
      mutationFn: () => new Promise<void>((resolve) => (release = resolve)),
    });
    transaction.mutate(() => {
      collection.update('a', (row) => {
        row.title = 'Local';
      });
    });
    const persisted = transaction.isPersisted.promise;
    emitOther('Remote');
    await sleep(50);
    expect(collection.base.get('b')?.title).toBe('Other');
    release();
    await persisted;
    expect(collection.base.get('b')?.title).toBe('Remote');
  });
});

describe('library reads', () => {
  it('lets the initial load take longer than the refetch deadline', async () => {
    const { collection } = await liveCollection({ initialReadMs: 120 });
    expect(collection.base.get('a')?.title).toBe('Old');
  });
});

describe('optimisticEdit on a real collection', () => {
  it('confirms through realtime while the transaction persists, without a refetch or a flicker back', async () => {
    const { collection, emit, edit, titles, fetches } = await liveCollection();
    const before = fetches();
    const started = Date.now();
    await edit(async () => {
      emit('New');
    });
    // The transaction completes after `accepted` resolves.
    await sleep(100);
    expect(Date.now() - started).toBeLessThan(1000);
    expect(fetches()).toBe(before);
    expect(collection.base.get('a')?.title).toBe('New');
    expect(collection.get('a')?.title).toBe('New');
    expect(titles).not.toContain('Old');
  });

  it('keeps the confirmed values visible when the event follows the response', async () => {
    const { collection, emit, edit, titles, fetches } = await liveCollection();
    const before = fetches();
    await edit(async () => {
      setTimeout(() => emit('New'), 20);
    });
    await sleep(150);
    expect(fetches()).toBe(before);
    expect(collection.base.get('a')?.title).toBe('New');
    expect(titles).not.toContain('Old');
  });

  it('falls back to a refetch, which commits while persisting, when realtime is down', async () => {
    const { collection, store, edit, titles, fetches } = await liveCollection();
    const before = fetches();
    const down = {
      subscribe: async () => {
        throw new Error('realtime down');
      },
    } as unknown as RecordService;
    await edit(async () => {
      store('New');
    }, down);
    await sleep(100);
    expect(fetches()).toBe(before + 1);
    expect(collection.base.get('a')?.title).toBe('New');
    expect(titles).not.toContain('Old');
  });

  it('rolls the optimistic row back when the request fails', async () => {
    const { collection, edit } = await liveCollection();
    await expect(
      edit(async () => {
        throw new Error('nope');
      }),
    ).rejects.toThrow('nope');
    await sleep(50);
    expect(collection.get('a')?.title).toBe('Old');
  });

  it('reads the values back through a later refetch when the first one stalls', async () => {
    const { collection, store, edit, titles, fetches, stall } = await liveCollection();
    const before = fetches();
    const down = {
      subscribe: async () => {
        throw new Error('realtime down');
      },
    } as unknown as RecordService;
    stall(true);
    await edit(async () => {
      store('New');
    }, down);
    await sleep(100);
    expect(fetches()).toBe(before + 1);
    expect(collection.base.get('a')?.title).toBe('Old');
    expect(collection.get('a')?.title).toBe('New');
    stall(false);
    await sleep(700);
    expect(fetches()).toBe(before + 2);
    expect(collection.base.get('a')?.title).toBe('New');
    expect(titles).not.toContain('Old');
  });

  describe('while an accepted edit still waits for its values', () => {
    const down = {
      subscribe: async () => {
        throw new Error('realtime down');
      },
    } as unknown as RecordService;

    it('applies the realtime update of another row, and keeps the edit visible', async () => {
      const { collection, emitOther, store, edit, titles, stall } = await liveCollection();
      stall(true);
      await edit(async () => {
        store('New');
      }, down);
      await sleep(100);
      expect(collection.base.get('a')?.title).toBe('Old');
      emitOther('Fresh');
      await sleep(50);
      expect(collection.base.get('b')?.title).toBe('Fresh');
      expect(collection.get('b')?.title).toBe('Fresh');
      expect(collection.get('a')?.title).toBe('New');
      stall(false);
      await sleep(700);
      expect(collection.base.get('a')?.title).toBe('New');
      expect(collection.get('a')?.title).toBe('New');
      expect(titles).not.toContain('Old');
    });

    it('keeps its values when a later edit of the same row fails', async () => {
      const { collection, store, edit, stall } = await liveCollection();
      stall(true);
      await edit(async () => {
        store('New');
      }, down);
      await expect(
        edit(
          async () => {
            throw new Error('nope');
          },
          down,
          'Rejected',
        ),
      ).rejects.toThrow('nope');
      await sleep(50);
      expect(collection.get('a')?.title).toBe('New');
      stall(false);
      await sleep(700);
    });

    it('never shows an older edit over a newer one on the same row while the older one still waits', async () => {
      const { collection, store, emit, edit, titles, stall, realtime } = await liveCollection();
      stall(true);
      realtime(false);
      await edit(async () => store('One'), undefined, 'One');
      realtime(true);
      await edit(async () => emit('Two'), undefined, 'Two');
      const shown = titles.indexOf('Two');
      await sleep(100);
      expect(collection.base.get('a')?.title).toBe('Two');
      expect(collection.get('a')?.title).toBe('Two');
      expect(titles.slice(shown)).not.toContain('One');
      stall(false);
      await sleep(900);
      expect(collection.base.get('a')?.title).toBe('Two');
      expect(collection.get('a')?.title).toBe('Two');
      expect(titles.slice(shown)).not.toContain('One');
    });

    it('lets the newer edit win when the realtime events of both arrive after both responses', async () => {
      const { collection, store, notify, edit, titles } = await liveCollection();
      await edit(async () => store('One'), undefined, 'One');
      await edit(async () => store('Two'), undefined, 'Two');
      const shown = titles.indexOf('Two');
      notify('One');
      await sleep(100);
      expect(collection.get('a')?.title).toBe('Two');
      notify('Two');
      await sleep(100);
      expect(collection.base.get('a')?.title).toBe('Two');
      expect(collection.get('a')?.title).toBe('Two');
      expect(titles.slice(shown)).not.toContain('One');
    });
  });
});
