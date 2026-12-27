import type { PlayerState } from '@/shared';
import { pendingEdits } from './pending-edits';
import { moved } from './queue-order';
import { describe, expect, it } from 'bun:test';

const record = (...list: string[]) => ({ list, order: list.map((_, at) => at), index: 0, track: list[0], shuffle: false }) as PlayerState;

const playOrder = (state: PlayerState) => state.order.map((at) => state.list[at]);

describe('pendingEdits', () => {
  it('keeps a later move on screen when the answer to an earlier one lands', () => {
    const edits = pendingEdits<PlayerState>();
    const first = edits.add((state) => moved(state, 'd', 'b'));
    edits.add((state) => moved(state, 'c', 'd'));
    expect(playOrder(edits.over(record('a', 'b', 'c', 'd')))).toEqual(['a', 'c', 'd', 'b']);

    first();
    expect(playOrder(edits.over(record('a', 'd', 'b', 'c')))).toEqual(['a', 'c', 'd', 'b']);
  });

  it('shows a move again over a record that already has it without changing it', () => {
    const edits = pendingEdits<PlayerState>();
    edits.add((state) => moved(state, 'd', 'b'));
    expect(playOrder(edits.over(record('a', 'd', 'b', 'c')))).toEqual(['a', 'd', 'b', 'c']);
  });

  it('undoes a refused move by taking it off, whatever arrived meanwhile', () => {
    const edits = pendingEdits<PlayerState>();
    const refused = edits.add((state) => moved(state, 'c', 'a'));
    const meanwhile = { ...record('a', 'b', 'c'), position: 12 };
    expect(playOrder(edits.over(meanwhile))).toEqual(['c', 'a', 'b']);

    refused();
    expect(edits.over(meanwhile)).toBe(meanwhile);
  });
});
