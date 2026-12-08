import { deadlineFetch, deadlineReads } from './deadline-fetch';
import { describe, expect, it } from 'bun:test';

// Never answers; rejects as fetch does once its signal aborts, or at once when it already has.
const hanging = (_input: RequestInfo | URL, init?: RequestInit) =>
  new Promise<Response>((_resolve, reject) => {
    const aborted = () => reject(new DOMException('Aborted', 'AbortError'));
    if (init?.signal?.aborted) {
      aborted();
    }
    init?.signal?.addEventListener('abort', aborted);
  });

describe('deadlineFetch', () => {
  it('aborts a read that outlives the deadline', async () => {
    await expect(deadlineFetch(20, hanging)('/list')).rejects.toMatchObject({ name: 'AbortError' });
  });

  it('lets a read that answers in time through', async () => {
    const response = new Response('ok');
    expect(await deadlineFetch(1000, async () => response)('/list')).toBe(response);
  });

  it('still honours the signal of the caller', async () => {
    const caller = new AbortController();
    const read = deadlineFetch(1000, hanging)('/list', { signal: caller.signal });
    caller.abort();
    await expect(read).rejects.toMatchObject({ name: 'AbortError' });
    await expect(deadlineFetch(1000, hanging)('/list', { signal: caller.signal })).rejects.toMatchObject({ name: 'AbortError' });
  });
});

describe('deadlineReads', () => {
  // Answers after 60ms unless aborted first.
  const slow = (_input: RequestInfo | URL, init?: RequestInit) =>
    new Promise<Response>((resolve, reject) => {
      const timer = setTimeout(() => resolve(new Response('ok')), 60);
      init?.signal?.addEventListener('abort', () => {
        clearTimeout(timer);
        reject(new DOMException('Aborted', 'AbortError'));
      });
    });

  it('leaves a read outside `during` unbounded, such as the initial load', async () => {
    const reads = deadlineReads(20, slow);
    expect(await (await reads.fetch('/list')).text()).toBe('ok');
  });

  it('bounds the reads made inside `during`', async () => {
    const reads = deadlineReads(20, slow);
    await expect(reads.during(() => reads.fetch('/list'))).rejects.toMatchObject({ name: 'AbortError' });
  });

  it('stops bounding once `during` ends, even when it failed', async () => {
    const reads = deadlineReads(20, slow);
    await reads.during(() => Promise.reject(new Error('offline'))).catch(() => {});
    expect(await (await reads.fetch('/list')).text()).toBe('ok');
  });
});
