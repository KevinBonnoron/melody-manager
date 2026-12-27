import type { PlayerState, Track } from '@/shared';

/** Where tracks handed to the queue go: straight after the one playing, or after everything already there. */
export type QueuePlacement = 'next' | 'end';

/** queueable keeps the tracks that can be handed to the queue: ones that can be played and that the listener has not ignored. */
export function queueable(tracks: readonly Track[], ignored: (id: string) => boolean): Track[] {
  return tracks.filter((track) => track.availability !== 'none' && !ignored(track.id));
}

/** playingAt is the place in the list of the track being played, or undefined when that track has outlived the list. */
function playingAt(state: PlayerState): number | undefined {
  const here = state.order[state.index];
  return here !== undefined && state.list[here] === state.track ? here : undefined;
}

/** addable leaves out the track being played, which the server does not move from under the playhead. */
export function addable(state: PlayerState, tracks: readonly Track[]): Track[] {
  const playing = playingAt(state) === undefined ? null : state.track;
  return tracks.filter((track) => track.id !== playing);
}

/**
 * moveOf turns a drag from one row to another into the move the server takes:
 * the track, and the one it lands in front of, or null when it lands last.
 * Naming the neighbour rather than counting keeps the move meaning the same
 * thing against a list another device has changed in the meantime.
 */
export function moveOf(ids: readonly string[], from: number, to: number): { trackId: string; before: string | null } | null {
  if (from === to || from < 0 || to < 0 || from >= ids.length || to >= ids.length) {
    return null;
  }

  const arranged = ids.filter((_, at) => at !== from);
  arranged.splice(to, 0, ids[from]);
  return { trackId: ids[from], before: arranged[to + 1] ?? null };
}

/**
 * moved is the record as the server will leave it after a move, so that the
 * row dropped stays where it was put rather than springing back until the
 * answer lands. The playhead stays on the track it was on, or on the first of
 * what is queued when what is playing has outlived the list.
 */
export function moved(state: PlayerState, trackId: string, before: string | null): PlayerState {
  const from = state.list.indexOf(trackId);
  const to = before === null ? -1 : state.list.indexOf(before);
  if (from < 0 || trackId === before || (before !== null && to < 0)) {
    return state;
  }

  const playing = playingAt(state);
  const order = state.order.filter((at) => at !== from);
  const slot = to < 0 ? -1 : order.indexOf(to);
  order.splice(slot < 0 ? order.length : slot, 0, from);
  const index = playing === undefined ? state.index : order.indexOf(playing);
  return { ...state, order, index };
}
