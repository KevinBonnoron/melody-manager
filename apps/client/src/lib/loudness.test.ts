import { DEFAULT_LOUDNESS_TARGET, gainFactor, loudnessTarget, normalizationGain, playbackGain } from './loudness';
import { describe, expect, it } from 'bun:test';

describe('normalizationGain', () => {
  it('turns a loud master down to the target', () => {
    expect(normalizationGain({ loudness: -8, loudnessPeak: 0.5 }, -14)).toBeCloseTo(-6);
  });

  it('turns a quiet track up as far as its peak allows', () => {
    expect(normalizationGain({ loudness: -20, loudnessPeak: -9 }, -14)).toBeCloseTo(6);
    expect(normalizationGain({ loudness: -20, loudnessPeak: -4 }, -14)).toBeCloseTo(3);
    expect(normalizationGain({ loudness: -18, loudnessPeak: 0.3 }, -14)).toBe(0);
  });

  it('keeps boosts and cuts within limits', () => {
    expect(normalizationGain({ loudness: -45, loudnessPeak: -35 }, -14)).toBe(12);
    expect(normalizationGain({ loudness: 20, loudnessPeak: 20 }, -14)).toBe(-30);
  });

  it('leaves a track that has not been measured alone', () => {
    expect(normalizationGain({ loudness: 0, loudnessPeak: 0 }, -14)).toBe(0);
    expect(normalizationGain({}, -14)).toBe(0);
    expect(normalizationGain(null, -14)).toBe(0);
  });
});

describe('loudnessTarget', () => {
  it('falls back to the default and stays within range', () => {
    expect(loudnessTarget(undefined)).toBe(DEFAULT_LOUDNESS_TARGET);
    expect(loudnessTarget(0)).toBe(DEFAULT_LOUDNESS_TARGET);
    expect(loudnessTarget(-18)).toBe(-18);
    expect(loudnessTarget(-60)).toBe(-30);
    expect(loudnessTarget(2)).toBe(-5);
  });
});

describe('playbackGain', () => {
  const loud = { loudness: -8, loudnessPeak: 0.5 };

  it('plays at the track level unless the account asked for normalization', () => {
    expect(playbackGain(loud, null)).toBe(1);
    expect(playbackGain(loud, { normalizeLoudness: false, loudnessTarget: -14 })).toBe(1);
  });

  it('applies the gain for the chosen target as a factor', () => {
    expect(playbackGain(loud, { normalizeLoudness: true })).toBeCloseTo(gainFactor(-6));
    expect(playbackGain(loud, { normalizeLoudness: true, loudnessTarget: -18 })).toBeCloseTo(0.3162, 3);
  });
});
