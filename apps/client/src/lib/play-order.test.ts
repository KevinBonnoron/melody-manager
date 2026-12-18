import type { PlayerState, Track } from '@/shared';
import { playable, queueOf, startedFrom } from './play-order';
import { describe, expect, it } from 'bun:test';

const library = (...ids: string[]) => new Map(ids.map((id) => [id, { id, title: id } as Track]));

const state = (list: string[], order: number[]) => ({ list, order }) as Pick<PlayerState, 'list' | 'order'>;

describe('queueOf', () => {
  it('reads the list in the order it is played', () => {
    const queue = queueOf(state(['a', 'b', 'c'], [2, 0, 1]), library('a', 'b', 'c'));
    expect(queue.map((t) => t.id)).toEqual(['c', 'a', 'b']);
  });

  it('is empty when nothing is queued', () => {
    expect(queueOf(state([], []), library('a'))).toEqual([]);
  });

  it('leaves out a track the library does not know', () => {
    const queue = queueOf(state(['a', 'gone', 'c'], [0, 1, 2]), library('a', 'c'));
    expect(queue.map((t) => t.id)).toEqual(['a', 'c']);
  });

  it('survives an order pointing past its list', () => {
    const queue = queueOf(state(['a'], [0, 7]), library('a'));
    expect(queue.map((t) => t.id)).toEqual(['a']);
  });

  it('shows nothing when the library has not loaded yet', () => {
    expect(queueOf(state(['a', 'b'], [0, 1]), new Map())).toEqual([]);
  });
});

const tracks = (...ids: string[]) => ids.map((id) => ({ id, availability: id.startsWith('x') ? 'none' : 'file' }) as Track);

describe('startedFrom', () => {
  it('holds for the list the tracks were handed over as', () => {
    expect(startedFrom(['a', 'b', 'c'], tracks('a', 'b', 'c'))).toBe(true);
  });

  it('holds once the player has extended the list', () => {
    expect(startedFrom(['a', 'b', 'c', 'd', 'e'], tracks('a', 'b', 'c'))).toBe(true);
  });

  it('does not hold for another list sharing the playing track', () => {
    expect(startedFrom(['b', 'a', 'c'], tracks('a', 'b', 'c'))).toBe(false);
    expect(startedFrom(['q', 'a', 'b', 'c'], tracks('a', 'b', 'c'))).toBe(false);
  });

  it('does not hold for a list that stops short of the tracks', () => {
    expect(startedFrom(['a', 'b'], tracks('a', 'b', 'c'))).toBe(false);
  });

  it('holds whether or not the unplayable tracks were handed over', () => {
    expect(startedFrom(['a', 'x1', 'b'], tracks('a', 'x1', 'b'))).toBe(true);
    expect(startedFrom(['a', 'b'], tracks('a', 'x1', 'b'))).toBe(true);
  });

  it('holds for nothing when no track can be played', () => {
    expect(startedFrom([], [])).toBe(false);
    expect(startedFrom(['x1'], tracks('x1'))).toBe(false);
  });

  it('matches a track listed twice against the one the player keeps', () => {
    expect(startedFrom(['a', 'b'], tracks('a', 'b', 'a'))).toBe(true);
  });
});

describe('playable', () => {
  it('leaves out what cannot be played and keeps the order', () => {
    expect(playable(tracks('a', 'x1', 'b', 'x2', 'c')).map((t) => t.id)).toEqual(['a', 'b', 'c']);
  });

  it('is empty when no track can be played', () => {
    expect(playable(tracks('x1', 'x2'))).toEqual([]);
    expect(playable([])).toEqual([]);
  });
});
