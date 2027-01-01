import type { PlayerState } from '@/shared';

type Queue = Pick<PlayerState, 'list' | 'order' | 'index' | 'track' | 'repeat'>;

export function queueBounds({ list, order, index, track, repeat }: Queue): { next?: string; previous?: string } {
  if (!order.length) {
    return {};
  }
  // A replaced queue can start under a track that is still playing.
  const next = list[order[index]] === track ? index + 1 : index;
  const loop = repeat === 'all';
  return {
    next: list[order[loop && next === order.length ? 0 : next]],
    previous: list[order[loop && index === 0 ? order.length - 1 : index - 1]],
  };
}
