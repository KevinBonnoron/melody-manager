import type { RecordModel, RecordService } from 'pocketbase';
import { optimisticEdit, serializeRefetch, watchSync } from './optimistic-edit';
import { describe, expect, it, jest } from 'bun:test';

type Listener = (event: { action: string; record: RecordModel }) => void;

function fakeService() {
  const listeners: Listener[] = [];
  const service = {
    subscribe: async (_topic: string, listener: Listener) => {
      listeners.push(listener);
      return async () => {};
    },
  } as unknown as RecordService;
  const emit = (record: RecordModel, action = 'update') => {
    for (const listener of listeners) {
      listener({ action, record });
    }
  };
  return { service, emit };
}

describe('optimisticEdit', () => {
  it('still sends the request when the edit changes no row', async () => {
    let sent = 0;
    const result = await optimisticEdit({
      apply: () => {},
      request: async () => {
        sent += 1;
        return 'done';
      },
      synced: [],
    });
    expect(result).toBe('done');
    expect(sent).toBe(1);
  });

  it('rejects when the request of a row-less edit fails', async () => {
    const failing = optimisticEdit({
      apply: () => {},
      request: async () => {
        throw new Error('nope');
      },
      synced: [],
    });
    await expect(failing).rejects.toThrow('nope');
  });

  it('rejects instead of throwing when the edit cannot be applied, and sends nothing', async () => {
    let sent = 0;
    const failing = optimisticEdit({
      apply: () => {
        throw new Error('missing track');
      },
      request: async () => {
        sent += 1;
      },
      synced: [],
    });
    await expect(failing).rejects.toThrow('missing track');
    expect(sent).toBe(0);
  });

  it('resolves on acceptance, then refetches when a row-less edit never reaches realtime', async () => {
    jest.useFakeTimers();
    try {
      const { service } = fakeService();
      let refetched = 0;
      const result = await optimisticEdit({
        apply: () => {},
        request: async () => 'done',
        synced: [
          {
            service,
            ids: ['a'],
            refetch: serializeRefetch(async () => {
              refetched += 1;
            }),
            landed: () => true,
          },
        ],
      });
      expect(result).toBe('done');
      expect(refetched).toBe(0);
      jest.advanceTimersByTime(4000);
      await tick(0);
      expect(refetched).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });

  it('still sends the request and reconciles through a refetch when the realtime subscription rejects', async () => {
    const service = {
      subscribe: async () => {
        throw new Error('realtime down');
      },
    } as unknown as RecordService;
    let sent = 0;
    let refetched = 0;
    const result = await optimisticEdit({
      apply: () => {},
      request: async () => {
        sent += 1;
        return 'done';
      },
      synced: [
        {
          service,
          ids: ['a'],
          refetch: serializeRefetch(async () => {
            refetched += 1;
          }),
          landed: () => true,
        },
      ],
    });
    expect(result).toBe('done');
    expect(sent).toBe(1);
    for (let i = 0; i < 10; i++) {
      await Promise.resolve();
    }
    expect(refetched).toBe(1);
  });

  it('stops waiting for a hanging subscription, sends the request, and disposes the subscription that arrives late', async () => {
    jest.useFakeTimers();
    try {
      let ready: (stop: () => Promise<void>) => void = () => {};
      const service = {
        subscribe: () =>
          new Promise<() => Promise<void>>((resolve) => {
            ready = resolve;
          }),
      } as unknown as RecordService;
      let sent = 0;
      let refetched = 0;
      let disposed = 0;
      const edit = optimisticEdit({
        apply: () => {},
        request: async () => {
          sent += 1;
          return 'done';
        },
        synced: [
          {
            service,
            ids: ['a'],
            refetch: serializeRefetch(async () => {
              refetched += 1;
            }),
            landed: () => true,
          },
        ],
      });
      await tick(0);
      expect(sent).toBe(0);
      await tick(2000);
      expect(await edit).toBe('done');
      expect(sent).toBe(1);
      await tick(0);
      expect(refetched).toBe(1);
      ready(async () => {
        disposed += 1;
      });
      await tick(0);
      expect(disposed).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });
});

async function tick(ms: number) {
  jest.advanceTimersByTime(ms);
  for (let i = 0; i < 10; i++) {
    await Promise.resolve();
  }
}

describe('watchSync', () => {
  const refetch = serializeRefetch(() => Promise.resolve());

  it('is settled once the record carries the submitted values', async () => {
    const { service, emit } = fakeService();
    const watch = watchSync({ service, ids: ['a'], refetch, landed: (record) => record.name === 'New' });
    await watch.ready;
    emit({ id: 'a', name: 'Old' });
    emit({ id: 'a', name: 'New' });
    await watch.settled();
    watch.stop();
  });

  it('keeps waiting through an earlier event, then falls back to a refetch', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      let refetched = 0;
      const watch = watchSync({
        service,
        ids: ['a'],
        refetch: serializeRefetch(async () => {
          refetched += 1;
        }),
        landed: (record) => record.name === 'New',
      });
      await watch.ready;
      emit({ id: 'a', name: 'Old' });
      const settled = watch.settled();
      jest.advanceTimersByTime(4000);
      await settled;
      expect(refetched).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });

  it('does not settle on an earlier match that a later event undid', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      let refetched = 0;
      const watch = watchSync({
        service,
        ids: ['a'],
        refetch: serializeRefetch(async () => {
          refetched += 1;
        }),
        landed: (record) => record.name === 'New',
      });
      await watch.ready;
      emit({ id: 'a', name: 'New' });
      emit({ id: 'a', name: 'Middle' });
      const settled = watch.settled();
      await tick(100);
      expect(refetched).toBe(0);
      jest.advanceTimersByTime(4000);
      await settled;
      expect(refetched).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });

  it('does not settle when a later event undoes the match while the last refetch runs', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      let finish: () => void = () => {};
      const refetch = serializeRefetch(() => new Promise<void>((resolve) => (finish = resolve)));
      const running = refetch();
      await tick(0);
      const watch = watchSync({ service, ids: ['a'], refetch, landed: (record) => record.name === 'New' });
      await watch.ready;
      emit({ id: 'a', name: 'New' });
      let settled = false;
      watch.settled().then(() => (settled = true));
      await tick(0);
      emit({ id: 'a', name: 'Middle' });
      finish();
      await running;
      await tick(100);
      expect(settled).toBe(false);
      emit({ id: 'a', name: 'New' });
      await tick(100);
      await tick(50);
      expect(settled).toBe(true);
    } finally {
      jest.useRealTimers();
    }
  });

  it('waits for the collection to queue the event before settling', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      const watch = watchSync({ service, ids: ['a'], refetch, landed: (record) => record.name === 'New' });
      await watch.ready;
      let settled = false;
      watch.settled().then(() => (settled = true));
      emit({ id: 'a', name: 'New' });
      await tick(0);
      await tick(0);
      await tick(0);
      await tick(10);
      expect(settled).toBe(false);
      await tick(50);
      expect(settled).toBe(true);
    } finally {
      jest.useRealTimers();
    }
  });

  it('judges an event once the response it depends on is known', async () => {
    const { service, emit } = fakeService();
    let movedTo: string | undefined;
    let refetched = 0;
    const watch = watchSync({
      service,
      ids: ['a'],
      refetch: serializeRefetch(async () => {
        refetched += 1;
      }),
      landed: (record) => record.album === movedTo,
    });
    await watch.ready;
    emit({ id: 'a', album: 'x' });
    movedTo = 'x';
    await watch.settled();
    expect(refetched).toBe(0);
    watch.stop();
  });

  it('waits for a running refetch before dropping the optimistic rows', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      let finish: () => void = () => {};
      const refetch = serializeRefetch(() => new Promise<void>((resolve) => (finish = resolve)));
      const running = refetch();
      await tick(0);
      const watch = watchSync({ service, ids: ['a'], refetch, landed: () => true });
      await watch.ready;
      emit({ id: 'a' } as RecordModel);
      let settled = false;
      watch.settled().then(() => (settled = true));
      await tick(1000);
      expect(settled).toBe(false);
      finish();
      await running;
      await tick(0);
      await tick(50);
      expect(settled).toBe(true);
    } finally {
      jest.useRealTimers();
    }
  });

  it('retries a failed refetch before settling', async () => {
    jest.useFakeTimers();
    try {
      const { service } = fakeService();
      let refetched = 0;
      const watch = watchSync({
        service,
        ids: ['a'],
        refetch: serializeRefetch(async () => {
          refetched += 1;
          if (refetched < 3) {
            throw new Error('offline');
          }
        }),
        landed: () => true,
      });
      await watch.ready;
      const settled = watch.settled();
      await tick(4000);
      await tick(500);
      await tick(1000);
      await settled;
      expect(refetched).toBe(3);
    } finally {
      jest.useRealTimers();
    }
  });

  it('never settles on a failing refetch, so the confirmed optimistic rows stay', async () => {
    jest.useFakeTimers();
    try {
      const { service } = fakeService();
      let refetched = 0;
      let settled = false;
      const watch = watchSync({
        service,
        ids: ['a'],
        refetch: serializeRefetch(async () => {
          refetched += 1;
          throw new Error('offline');
        }),
        landed: () => true,
      });
      await watch.ready;
      watch.settled().then(
        () => (settled = true),
        () => (settled = true),
      );
      await tick(4000);
      for (const delay of [500, 1000, 2000, 4000, 8000, 16000, 30000, 30000]) {
        await tick(delay);
      }
      expect(refetched).toBe(9);
      expect(settled).toBe(false);
    } finally {
      jest.useRealTimers();
    }
  });

  it('settles when the record lands while refetches are failing', async () => {
    jest.useFakeTimers();
    try {
      const { service, emit } = fakeService();
      const watch = watchSync({
        service,
        ids: ['a'],
        refetch: serializeRefetch(() => Promise.reject(new Error('offline'))),
        landed: () => true,
      });
      await watch.ready;
      const settled = watch.settled();
      await tick(4000);
      emit({ id: 'a' } as RecordModel);
      await tick(50);
      await tick(50);
      await tick(50);
      await settled;
    } finally {
      jest.useRealTimers();
    }
  });
});

describe('serializeRefetch', () => {
  // Like the collection: a refetch that is no longer the newest resolves without committing anything.
  function fakeCollection() {
    let generation = 0;
    let committed = 0;
    const calls: Array<(ok: boolean) => void> = [];
    const refetch = () => {
      const mine = ++generation;
      return new Promise<void>((resolve, reject) => {
        calls.push((ok) => {
          if (mine !== generation) {
            resolve();
          } else if (ok) {
            committed += 1;
            resolve();
          } else {
            reject(new Error('offline'));
          }
        });
      });
    };
    return { refetch, calls, committed: () => committed };
  }

  const flush = async () => {
    for (let i = 0; i < 10; i++) {
      await Promise.resolve();
    }
  };

  it('never lets an older refetch resolve uncommitted while a newer one fails', async () => {
    const collection = fakeCollection();
    const refetch = serializeRefetch(collection.refetch);
    const first = refetch();
    const second = refetch();
    const third = refetch();
    const failed = second.catch((error: Error) => error.message);
    await flush();
    expect(collection.calls).toHaveLength(1);

    collection.calls[0](true);
    await first;
    expect(collection.committed()).toBe(1);

    await flush();
    expect(collection.calls).toHaveLength(2);
    collection.calls[1](false);
    expect(await failed).toBe('offline');

    await flush();
    collection.calls[2](true);
    await third;
    expect(collection.committed()).toBe(2);
  });

  it('lets overlapping refetches drop an uncommitted result without it', async () => {
    const collection = fakeCollection();
    const first = collection.refetch();
    const second = collection.refetch().catch(() => {});
    collection.calls[0](true);
    await first;
    expect(collection.committed()).toBe(0);
    collection.calls[1](false);
    await second;
  });
});
