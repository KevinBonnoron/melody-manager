const KEY = 'melody-manager-crossfade';

export const CROSSFADE_MAX = 12;

export function clampCrossfade(seconds: number): number {
  if (!Number.isFinite(seconds)) {
    return 0;
  }
  return Math.min(CROSSFADE_MAX, Math.max(0, Math.round(seconds)));
}

function read(): number {
  try {
    return clampCrossfade(Number.parseFloat(localStorage.getItem(KEY) ?? ''));
  } catch {
    return 0;
  }
}

let seconds: number | null = null;
const listeners = new Set<() => void>();

/** storedCrossfade is how long this device blends one track into the next, 0 for not at all. */
export function storedCrossfade(): number {
  if (seconds === null) {
    seconds = read();
  }
  return seconds;
}

export function rememberCrossfade(next: number): void {
  seconds = clampCrossfade(next);
  try {
    localStorage.setItem(KEY, String(seconds));
  } catch {
    // A browser refusing storage still fades; it just forgets the setting.
  }
  for (const listener of listeners) {
    listener();
  }
}

export function subscribeCrossfade(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
