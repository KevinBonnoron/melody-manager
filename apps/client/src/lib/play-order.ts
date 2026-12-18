import type { PlayerState, Track } from '@/shared';

/**
 * queueOf is the list in the order it is played, not the order it was given.
 * Entries the library cannot resolve are left out rather than shown as holes,
 * and an order that has drifted from its list does not throw.
 */
export function queueOf(state: Pick<PlayerState, 'list' | 'order'>, tracksById: Map<string, Track>): Track[] {
  const out: Track[] = [];
  for (const at of state.order) {
    const track = tracksById.get(state.list[at]);
    if (track) {
      out.push(track);
    }
  }
  return out;
}

/**
 * startedFrom says whether the list opens with these tracks, in their order.
 * Unplayable ones are passed over on both sides: a page hands them to the
 * player and a card leaves them out, and either is the same run.
 */
export function startedFrom(list: readonly string[], tracks: readonly Track[]): boolean {
  const unplayable = new Set<string>();
  const wanted: string[] = [];
  const seen = new Set<string>();
  for (const track of tracks) {
    if (track.availability === 'none') {
      unplayable.add(track.id);
    } else if (!seen.has(track.id)) {
      seen.add(track.id);
      wanted.push(track.id);
    }
  }
  if (wanted.length === 0) {
    return false;
  }

  let at = 0;
  for (const id of list) {
    if (unplayable.has(id)) {
      continue;
    }
    if (id !== wanted[at]) {
      return false;
    }
    if (++at === wanted.length) {
      return true;
    }
  }
  return false;
}

/** playable is what can be heard of the tracks, in the order they were given. */
export function playable(tracks: readonly Track[]): Track[] {
  return tracks.filter((track) => track.availability !== 'none');
}
