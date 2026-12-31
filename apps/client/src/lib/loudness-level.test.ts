import { LoudnessLevel, LoudnessLevels } from './loudness-level';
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

describe('LoudnessLevels', () => {
  const two = () => {
    const gains: Record<string, number> = { loud: 0.5, quiet: 2 };
    const calls: [string, string, number][] = [];
    const [first, second] = [{ id: 'first' }, { id: 'second' }] as unknown as HTMLAudioElement[];
    const connect = (audio: HTMLAudioElement) => ({
      param: {
        setValueAtTime: (value: number) => calls.push([audio.id, 'jump', value]),
        setTargetAtTime: (value: number) => calls.push([audio.id, 'ease', value]),
        cancelScheduledValues: () => undefined,
      } as unknown as AudioParam,
      now: () => 0,
    });
    return { levels: new LoudnessLevels((trackId) => gains[trackId] ?? 1), calls, first, second, connect };
  };

  it('gives the next track its level without touching the one playing', () => {
    const { levels, calls, first, second, connect } = two();
    levels.route(connect);
    levels.hold(first, 'loud');
    calls.length = 0;

    levels.hold(second, 'quiet');
    expect(calls).toEqual([['second', 'jump', 2]]);
  });

  it('routes the elements already holding a track when it is turned on', () => {
    const { levels, calls, first, second, connect } = two();
    levels.hold(first, 'loud');
    levels.hold(second, 'quiet');
    expect(calls).toEqual([]);

    levels.route(connect);
    expect(calls).toEqual([
      ['first', 'jump', 0.5],
      ['second', 'jump', 2],
    ]);
  });

  it('eases every element into a setting that changed', () => {
    const { levels, calls, first, second, connect } = two();
    levels.route(connect);
    levels.hold(first, 'loud');
    levels.hold(second, 'quiet');
    calls.length = 0;

    levels.follow(() => 1);
    expect(calls).toEqual([
      ['first', 'ease', 1],
      ['second', 'ease', 1],
    ]);
  });
});
