import type { PlayerState } from '@/shared';
import { cueDue, durationOf, fadeGains, fadeLength, heardThrough, PRELOAD_AHEAD, preloadDue, upcomingTrack } from './up-next';
import { describe, expect, it } from 'bun:test';

type Walk = Pick<PlayerState, 'track' | 'list' | 'order' | 'index' | 'repeat'>;

const walk = (over: Partial<Walk> = {}): Walk => ({ track: 'a', list: ['a', 'b', 'c'], order: [0, 1, 2], index: 0, repeat: 'none', ...over });

describe('upcomingTrack', () => {
  it('is the next track in the order', () => {
    expect(upcomingTrack(walk())).toBe('b');
  });

  it('follows a shuffled order rather than the list', () => {
    expect(upcomingTrack(walk({ order: [0, 2, 1] }))).toBe('c');
  });

  it('is nothing at the end of a list that does not repeat', () => {
    expect(upcomingTrack(walk({ track: 'c', index: 2 }))).toBeNull();
  });

  it('wraps to the start of a list that repeats', () => {
    expect(upcomingTrack(walk({ track: 'c', index: 2, repeat: 'all' }))).toBe('a');
  });

  it('is the same track when one track repeats', () => {
    expect(upcomingTrack(walk({ track: 'b', index: 1, repeat: 'one' }))).toBe('b');
  });

  it('is the head of a list replaced under the track playing', () => {
    expect(upcomingTrack(walk({ track: 'x' }))).toBe('a');
  });

  it('is nothing when nothing is playing', () => {
    expect(upcomingTrack(walk({ track: '' }))).toBeNull();
  });

  it('is nothing when the list is empty', () => {
    expect(upcomingTrack(walk({ list: [], order: [] }))).toBeNull();
  });
});

describe('durationOf', () => {
  it('prefers what the element measured', () => {
    expect(durationOf(181.5, 180)).toBe(181.5);
  });

  it('falls back on the library while the element knows nothing', () => {
    expect(durationOf(Number.NaN, 180)).toBe(180);
    expect(durationOf(Number.POSITIVE_INFINITY, 180)).toBe(180);
  });

  it('is zero when neither knows', () => {
    expect(durationOf(Number.NaN, 0)).toBe(0);
  });
});

describe('preloadDue', () => {
  it('starts loading the next track ahead of the end, earlier with a crossfade', () => {
    expect(preloadDue(PRELOAD_AHEAD + 1, 0)).toBe(false);
    expect(preloadDue(PRELOAD_AHEAD, 0)).toBe(true);
    expect(preloadDue(PRELOAD_AHEAD + 5, 6)).toBe(true);
  });
});

describe('fadeLength', () => {
  it('is the crossfade asked for', () => {
    expect(fadeLength(8, 200)).toBe(8);
  });

  it('is never more than half the track', () => {
    expect(fadeLength(12, 10)).toBe(5);
  });

  it('is never more than half the track that follows', () => {
    expect(fadeLength(12, 200, 10)).toBe(5);
    expect(fadeLength(12, 200, 0)).toBe(12);
  });

  it('is nothing when no crossfade is set', () => {
    expect(fadeLength(0, 200)).toBe(0);
  });
});

describe('cueDue', () => {
  it('cues once what is left fits in the fade', () => {
    expect(cueDue(8.1, 8)).toBe(false);
    expect(cueDue(8, 8)).toBe(true);
  });

  it('never cues without a fade', () => {
    expect(cueDue(0, 0)).toBe(false);
  });
});

describe('heardThrough', () => {
  it('counts a track played up to nine tenths', () => {
    expect(heardThrough(53, 60)).toBe(false);
    expect(heardThrough(54, 60)).toBe(true);
  });

  it('counts a track played through to its fade', () => {
    expect(heardThrough(48, 60, 12)).toBe(true);
  });

  it('does not count one skipped into, nor one of unknown length', () => {
    expect(heardThrough(5, 60, 12)).toBe(false);
    expect(heardThrough(48, Number.NaN, Number.NaN)).toBe(false);
  });
});

describe('fadeGains', () => {
  it('runs from the outgoing track alone to the incoming one alone', () => {
    expect(fadeGains(0)).toEqual({ outgoing: 1, incoming: 0 });
    const end = fadeGains(1);
    expect(end.outgoing).toBeCloseTo(0);
    expect(end.incoming).toBeCloseTo(1);
  });

  it('keeps the power even through the middle', () => {
    for (const progress of [0.1, 0.25, 0.5, 0.75, 0.9]) {
      const { outgoing, incoming } = fadeGains(progress);
      expect(outgoing ** 2 + incoming ** 2).toBeCloseTo(1);
    }
  });

  it('holds at either end outside the fade', () => {
    expect(fadeGains(-1)).toEqual(fadeGains(0));
    expect(fadeGains(2)).toEqual(fadeGains(1));
  });
});
