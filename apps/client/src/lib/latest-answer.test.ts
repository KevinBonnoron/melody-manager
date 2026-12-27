import { latestAnswer } from './latest-answer';
import { describe, expect, it } from 'bun:test';

function holding(record: string[]) {
  let version = 0;
  let held = 'a';
  let reads = 0;
  return {
    land(state: string) {
      held = state;
      version++;
    },
    reads: () => reads,
    version: () => version,
    agrees: (answer: string) => answer === held,
    read: async () => {
      reads++;
      return record.shift() ?? held;
    },
  };
}

describe('latestAnswer', () => {
  it('takes the answer when nothing landed meanwhile', async () => {
    const held = holding([]);
    expect(await latestAnswer(async () => 'moved', held)).toBe('moved');
    expect(held.reads()).toBe(0);
  });

  it('takes the answer when what landed says the same', async () => {
    const held = holding([]);
    const order = async () => {
      held.land('moved');
      return 'moved';
    };
    expect(await latestAnswer(order, held)).toBe('moved');
    expect(held.reads()).toBe(0);
  });

  it('reads the record again when a clear landed before the answer to a move', async () => {
    const held = holding(['cleared']);
    const order = async () => {
      held.land('cleared');
      return 'moved';
    };
    expect(await latestAnswer(order, held)).toBe('cleared');
    expect(held.reads()).toBe(1);
  });

  it('keeps what is held when the record cannot be read', async () => {
    const held = { ...holding([]), read: () => Promise.reject(new Error('away')) };
    const order = async () => {
      held.land('cleared');
      return 'moved';
    };
    expect(await latestAnswer(order, held)).toBeNull();
  });

  it('lets a refused order through', async () => {
    expect(latestAnswer(() => Promise.reject(new Error('refused')), holding([]))).rejects.toThrow('refused');
  });
});
