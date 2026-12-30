import type { PlayerState } from '@/shared';

/** How long before a track ends the one after it starts loading, on top of the crossfade. */
export const PRELOAD_AHEAD = 30;

/**
 * upcomingTrack is the track the server plays when the current one runs out on
 * its own, worked out the way it does: the same track again when it repeats,
 * the head of a list replaced under it, the next in the order, or the first
 * again when the list repeats.
 */
export function upcomingTrack(state: Pick<PlayerState, 'track' | 'list' | 'order' | 'index' | 'repeat'>): string | null {
  if (!state.track) {
    return null;
  }

  const at = (slot: number) => {
    const index = state.order[slot];
    return index === undefined ? '' : (state.list[index] ?? '');
  };
  const current = at(state.index);
  if (state.repeat === 'one' && current) {
    return state.track;
  }
  if (current !== state.track) {
    return current || null;
  }
  if (state.index + 1 < state.order.length) {
    return at(state.index + 1) || null;
  }
  if (state.repeat === 'all') {
    return at(0) || null;
  }
  return null;
}

/** durationOf prefers what the element measured, and falls back on the library when it has not. */
export function durationOf(measured: number, listed: number): number {
  if (Number.isFinite(measured) && measured > 0) {
    return measured;
  }
  return Math.max(listed, 0);
}

export function preloadDue(remaining: number, crossfade: number): boolean {
  return remaining <= PRELOAD_AHEAD + crossfade;
}

/**
 * fadeLength keeps a crossfade to half of either track, so a short one is still
 * heard and has finished fading in before it fades out. A length of zero is one
 * that is not known.
 */
export function fadeLength(crossfade: number, duration: number, next = 0): number {
  const shortest = next > 0 ? Math.min(duration, next) : duration;
  return Math.max(0, Math.min(crossfade, shortest / 2));
}

export function cueDue(remaining: number, length: number): boolean {
  return length > 0 && remaining <= length;
}

const COMPLETED_AT = 0.9;

/**
 * heardThrough says whether a track counts as finished. What a fade still has
 * to play counts as heard, since nothing follows it past that point.
 */
export function heardThrough(listened: number, duration: number, fading = 0): boolean {
  return duration > 0 && listened + fading >= duration * COMPLETED_AT;
}

/** fadeGains is an equal-power curve, which keeps the loudness even through the middle of the fade. */
export function fadeGains(progress: number): { outgoing: number; incoming: number } {
  const p = Math.min(1, Math.max(0, progress));
  return { outgoing: Math.cos((p * Math.PI) / 2), incoming: Math.sin((p * Math.PI) / 2) };
}
