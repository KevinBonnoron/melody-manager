import { saveQueue } from './save-queue';
import { describe, expect, it } from 'bun:test';

describe('saveQueue', () => {
  it('starts a save to a field only once the previous one has settled, even if it failed', async () => {
    const queue = saveQueue();
    const events: string[] = [];
    const first = Promise.withResolvers<void>();
    const a = queue(['accent'], () =>
      first.promise.catch((error: unknown) => {
        events.push('cyan failed');
        throw error;
      }),
    );
    const b = queue(['accent'], async () => {
      events.push('rose started');
    });

    first.reject(new Error('offline'));
    await expect(a).rejects.toThrow('offline');
    await b;
    expect(events).toEqual(['cyan failed', 'rose started']);
  });

  it('does not hold a save back for another field', async () => {
    const queue = saveQueue();
    const first = Promise.withResolvers<void>();
    void queue(['accent'], () => first.promise);
    let saved = false;
    await queue(['theme'], async () => {
      saved = true;
    });
    expect(saved).toBe(true);
    first.resolve();
  });

  it('waits on every field a save touches', async () => {
    const queue = saveQueue();
    const events: string[] = [];
    const theme = Promise.withResolvers<void>();
    void queue(['theme'], () => theme.promise.then(() => events.push('theme saved')));
    const both = queue(['theme', 'accent'], async () => {
      events.push('both started');
    });
    const accent = queue(['accent'], async () => {
      events.push('accent started');
    });

    theme.resolve();
    await Promise.all([both, accent]);
    expect(events).toEqual(['theme saved', 'both started', 'accent started']);
  });
});
