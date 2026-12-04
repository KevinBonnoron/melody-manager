import type { PlayerState } from '@/shared';
import { withPlayhead } from './playhead-merge';
import { describe, expect, it } from 'bun:test';

const state: PlayerState = {
  track: 'a',
  position: 10,
  positionAt: '2026-01-01T10:00:00.000000000Z',
  beganAt: '2026-01-01T09:59:50.250000000Z',
  playing: true,
  waiting: false,
  devices: ['d1'],
  list: ['a', 'b'],
  order: [0, 1],
  index: 0,
  shuffle: false,
  repeat: 'none',
  now: '2026-01-01T10:00:00.000000000Z',
};

const event = { track: 'a', position: 25.5, positionAt: '2026-01-01T10:00:15.500000000Z', beganAt: '2026-01-01T09:59:50.250000000Z' };

describe('withPlayhead', () => {
  it('moves the playhead of the run it is about', () => {
    expect(withPlayhead(state, event)).toEqual({ ...state, position: 25.5, positionAt: event.positionAt });
  });

  it('recognises the run whatever way its start is written', () => {
    const next = withPlayhead({ ...state, beganAt: '2026-01-01 09:59:50.250Z' }, event);
    expect(next.position).toBe(25.5);
  });

  it('ignores another track', () => {
    expect(withPlayhead(state, { ...event, track: 'b' })).toBe(state);
  });

  it('ignores an earlier run of the same track', () => {
    expect(withPlayhead(state, { ...event, beganAt: '2026-01-01T09:58:00.000000000Z' })).toBe(state);
  });

  it('ignores a state with no run to match', () => {
    expect(withPlayhead({ ...state, beganAt: '' }, { ...event, beganAt: '' })).toEqual({ ...state, beganAt: '' });
    expect(withPlayhead({ ...state, track: '' }, { ...event, track: '' }).position).toBe(10);
  });

  it('leaves the run, waiting and playing alone', () => {
    for (const held of [
      { waiting: true, playing: true },
      { waiting: false, playing: false },
    ]) {
      const next = withPlayhead({ ...state, ...held }, event);
      expect(next.beganAt).toBe(state.beganAt);
      expect(next.waiting).toBe(held.waiting);
      expect(next.playing).toBe(held.playing);
    }
  });
});
