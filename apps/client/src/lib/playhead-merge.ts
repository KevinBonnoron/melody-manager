import type { PlayerState, PlayheadEvent } from '@/shared';

export function withPlayhead(state: PlayerState, event: PlayheadEvent): PlayerState {
  if (!state.track || state.track !== event.track) {
    return state;
  }

  const run = Date.parse(state.beganAt);
  if (!Number.isFinite(run) || run !== Date.parse(event.beganAt)) {
    return state;
  }

  return { ...state, position: event.position, positionAt: event.positionAt };
}
