import type { Track, User } from '@/shared';

export const DEFAULT_LOUDNESS_TARGET = -14;
export const LOUDNESS_TARGETS = [
  { id: 'quiet', lufs: -18 },
  { id: 'normal', lufs: -14 },
  { id: 'loud', lufs: -11 },
] as const;

const MIN_TARGET = -30;
const MAX_TARGET = -5;
// A boost stops where the true peak would pass this, so evening out never clips.
const PEAK_CEILING = -1;
const MAX_BOOST = 12;
const MAX_CUT = -30;

/** The level an account asked for, the default one when it asked for none. */
export function loudnessTarget(value: number | undefined): number {
  if (!value || Number.isNaN(value)) {
    return DEFAULT_LOUDNESS_TARGET;
  }
  return Math.min(Math.max(value, MIN_TARGET), MAX_TARGET);
}

/** The change in dB that brings a track to target, none while it has not been measured. */
export function normalizationGain(track: Pick<Track, 'loudness' | 'loudnessPeak'> | null, target: number): number {
  const loudness = track?.loudness;
  if (!loudness) {
    return 0;
  }

  let gain = target - loudness;
  if (gain > 0) {
    gain = Math.min(gain, MAX_BOOST, Math.max(0, PEAK_CEILING - (track?.loudnessPeak ?? 0)));
  }
  return Math.max(gain, MAX_CUT);
}

export function gainFactor(db: number): number {
  return 10 ** (db / 20);
}

/** The gain a track is played at for an account, as a factor of its own level. */
export function playbackGain(track: Pick<Track, 'loudness' | 'loudnessPeak'> | null, user: Pick<User, 'normalizeLoudness' | 'loudnessTarget'> | null | undefined): number {
  if (!user?.normalizeLoudness) {
    return 1;
  }
  return gainFactor(normalizationGain(track, loudnessTarget(user.loudnessTarget)));
}
