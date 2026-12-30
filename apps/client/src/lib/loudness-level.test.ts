import { LoudnessLevel } from './loudness-level';
import { describe, expect, it } from 'bun:test';

function setup(gains: Record<string, number>) {
  const calls: [string, number][] = [];
  const param = {
    setValueAtTime: (value: number) => calls.push(['jump', value]),
    setTargetAtTime: (value: number) => calls.push(['ease', value]),
    cancelScheduledValues: () => undefined,
  } as unknown as AudioParam;
  const gainOf = (trackId: string) => gains[trackId] ?? 1;
  const level = new LoudnessLevel(gainOf);
  return { level, calls, gainOf, route: () => level.route(param, () => 0) };
}

describe('LoudnessLevel', () => {
  it('keeps the level of the track still playing until the next one is loaded', () => {
    const { level, calls, gainOf, route } = setup({ loud: 0.6, quiet: 4 });
    route();
    level.hold('loud');
    calls.length = 0;

    // The record has moved on and the page has rendered, but the stream token is still pending.
    level.follow((trackId) => gainOf(trackId));
    expect(calls).toEqual([]);

    level.hold('quiet');
    expect(calls).toEqual([['jump', 4]]);
  });

  it('eases into a measurement that arrives while the track plays', () => {
    const { level, calls, route } = setup({});
    route();
    level.hold('a');
    calls.length = 0;

    level.follow(() => 0.5);
    level.follow(() => 0.5);
    expect(calls).toEqual([['ease', 0.5]]);
  });

  it('starts at the level of the track already held when it is turned on', () => {
    const { level, calls, route } = setup({ a: 0.5 });
    level.hold('a');
    expect(calls).toEqual([]);

    route();
    expect(calls).toEqual([['jump', 0.5]]);
  });
});
