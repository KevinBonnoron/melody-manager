import type { PlayerState, Track } from '@/shared';
import { addable, moved, moveOf, queueable } from './queue-order';
import { describe, expect, it } from 'bun:test';

const record = (list: string[], order: number[], index = 0, track = list[order[index]]) => ({ list, order, index, track, shuffle: false }) as PlayerState;

const playOrder = (state: PlayerState) => state.order.map((at) => state.list[at]);

describe('moveOf', () => {
  const ids = ['a', 'b', 'c', 'd'];

  it('names the track a row dragged down lands in front of', () => {
    expect(moveOf(ids, 0, 2)).toEqual({ trackId: 'a', before: 'd' });
  });

  it('names the track a row dragged up lands in front of', () => {
    expect(moveOf(ids, 3, 1)).toEqual({ trackId: 'd', before: 'b' });
  });

  it('says a row dragged to the bottom lands last', () => {
    expect(moveOf(ids, 1, 3)).toEqual({ trackId: 'b', before: null });
  });

  it('is no move when the row lands where it was or outside the list', () => {
    expect(moveOf(ids, 2, 2)).toBeNull();
    expect(moveOf(ids, -1, 2)).toBeNull();
    expect(moveOf(ids, 1, 4)).toBeNull();
  });
});

describe('moved', () => {
  it('puts the track in front of the one named', () => {
    expect(playOrder(moved(record(['a', 'b', 'c', 'd'], [0, 1, 2, 3]), 'd', 'b'))).toEqual(['a', 'd', 'b', 'c']);
  });

  it('puts the track last when nothing is named', () => {
    expect(playOrder(moved(record(['a', 'b', 'c'], [0, 1, 2]), 'a', null))).toEqual(['b', 'c', 'a']);
  });

  it('keeps the playhead on the track being played', () => {
    const state = moved(record(['a', 'b', 'c', 'd'], [0, 1, 2, 3], 1), 'd', 'a');
    expect(playOrder(state)).toEqual(['d', 'a', 'b', 'c']);
    expect(state.list[state.order[state.index]]).toBe('b');
  });

  it('takes the playhead along with the track being played', () => {
    const state = moved(record(['a', 'b', 'c'], [0, 1, 2], 0), 'a', null);
    expect(state.index).toBe(2);
  });

  it('leaves the playhead on the first queued track when what is playing has outlived the list', () => {
    const state = moved(record(['x', 'y'], [0, 1], 0, 'a'), 'x', null);
    expect(playOrder(state)).toEqual(['y', 'x']);
    expect(state.index).toBe(0);
  });

  it('follows the play order rather than the list under shuffle', () => {
    expect(playOrder(moved(record(['a', 'b', 'c', 'd'], [0, 3, 2, 1]), 'b', 'd'))).toEqual(['a', 'b', 'd', 'c']);
  });

  it('changes nothing for a track or a neighbour the list does not hold', () => {
    const state = record(['a', 'b'], [0, 1]);
    expect(moved(state, 'z', 'a')).toBe(state);
    expect(moved(state, 'a', 'z')).toBe(state);
    expect(moved(state, 'a', 'a')).toBe(state);
  });
});

describe('queueable', () => {
  const track = (id: string, availability: Track['availability'] = 'file') => ({ id, availability }) as Track;

  it('leaves out tracks that cannot be played or were ignored, keeping the order', () => {
    const tracks = [track('a'), track('b', 'none'), track('c'), track('d')];
    expect(queueable(tracks, (id) => id === 'c').map((t) => t.id)).toEqual(['a', 'd']);
  });
});

describe('addable', () => {
  const tracks = [{ id: 'a' }, { id: 'b' }] as Track[];

  it('leaves out the track being played', () => {
    expect(addable(record(['a', 'b'], [0, 1]), tracks).map((track) => track.id)).toEqual(['b']);
  });

  it('keeps the track being played once it has outlived the list', () => {
    expect(addable(record(['b'], [0], 0, 'a'), tracks).map((track) => track.id)).toEqual(['a', 'b']);
  });
});
