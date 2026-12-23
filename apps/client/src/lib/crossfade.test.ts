import { CROSSFADE_MAX, clampCrossfade, rememberCrossfade, storedCrossfade, subscribeCrossfade } from './crossfade';
import { describe, expect, it } from 'bun:test';

describe('clampCrossfade', () => {
  it('keeps whole seconds between off and the longest fade', () => {
    expect(clampCrossfade(4.4)).toBe(4);
    expect(clampCrossfade(-3)).toBe(0);
    expect(clampCrossfade(CROSSFADE_MAX + 10)).toBe(CROSSFADE_MAX);
  });

  it('reads anything that is not a number as off', () => {
    expect(clampCrossfade(Number.NaN)).toBe(0);
  });
});

describe('rememberCrossfade', () => {
  it('tells whoever is listening and is read back', () => {
    let heard = 0;
    const stop = subscribeCrossfade(() => heard++);
    rememberCrossfade(6);
    stop();
    rememberCrossfade(7);

    expect(heard).toBe(1);
    expect(storedCrossfade()).toBe(7);
  });
});
