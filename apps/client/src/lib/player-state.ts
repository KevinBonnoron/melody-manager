import { playerClient } from '@/clients/player.client';
import { subscribePlayhead } from '@/lib/device-presence';
import { latestAnswer } from '@/lib/latest-answer';
import { pendingEdits } from '@/lib/pending-edits';
import { withPlayhead } from '@/lib/playhead-merge';
import { pb } from '@/lib/pocketbase';
import { measure } from '@/lib/server-clock';
import type { PlaybackState, PlayerState } from '@/shared';

const nothing: PlayerState = {
  track: '',
  position: 0,
  positionAt: '',
  beganAt: '',
  playing: false,
  waiting: false,
  devices: [],
  list: [],
  order: [],
  index: 0,
  shuffle: false,
  repeat: 'none',
  now: '',
};

// What the server last said, and what is shown: the same, with the changes it
// has not answered yet laid over it.
let base: PlayerState = nothing;
let state: PlayerState = nothing;
const edits = pendingEdits<PlayerState>();
let seen = false;
// Counts what has been applied, so that an answer which was already on its way
// when a newer one landed can be recognised as behind and dropped. Orders,
// realtime and a read of the record all describe the same thing and none of
// them arrives in order.
let applied = 0;
// The same without the playheads, which move the position and nothing else.
let landed = 0;
let watching: Promise<() => void> | null = null;
const listeners = new Set<() => void>();

function announce() {
  for (const listener of listeners) {
    listener();
  }
}

/**
 * apply takes the state an order answered with. Orders and realtime describe
 * the same record, and whichever arrives last is the one that saw it last.
 */
export function apply(next: PlayerState) {
  landed++;
  hold(next);
}

function hold(next: PlayerState) {
  base = next;
  seen = true;
  applied++;
  show();
}

function agrees(answer: PlayerState): boolean {
  const said = ({ track, playing, waiting, devices, list, order, index, shuffle, repeat }: PlayerState) => JSON.stringify([track, playing, waiting, devices, list, order, index, shuffle, repeat]);
  return said(answer) === said(base);
}

/** give sends an order and holds what it answers, unless something newer has landed since. */
export async function give(order: () => Promise<PlayerState>): Promise<void> {
  const answer = await latestAnswer(order, { version: () => landed, agrees, read: () => playerClient.state() });
  if (answer) {
    apply(answer);
  }
}

function show() {
  state = edits.over(base);
  announce();
}

/**
 * anticipate shows a change before the server has taken it, and keeps showing
 * it over whatever arrives in the meantime. What it returns takes the change
 * off once the server has answered: the answer has it by then, and a refusal
 * leaves what the server last said, which is the change undone.
 */
export function anticipate(edit: (state: PlayerState) => PlayerState): () => void {
  const drop = edits.add(edit);
  show();
  return () => {
    drop();
    show();
  };
}

/** ready says whether the record has been read at least once. Until it has,
 * an empty state means "not known yet" rather than "nothing is playing", and
 * acting on it claims a playback that may already be somewhere else. */
export function ready(): boolean {
  return seen;
}

function fromRecord(record: PlaybackState): PlayerState {
  return {
    track: record.track ?? '',
    position: record.position ?? 0,
    positionAt: record.positionAt ?? '',
    beganAt: record.beganAt ?? '',
    playing: record.playing ?? false,
    waiting: record.waiting ?? false,
    devices: record.devices ?? [],
    list: record.list ?? [],
    order: record.order ?? [],
    index: record.index ?? 0,
    shuffle: record.shuffle ?? false,
    repeat: record.repeat ?? 'none',
    now: new Date().toISOString(),
  };
}

async function watch(): Promise<() => void> {
  try {
    apply(await playerClient.state());
  } catch (error) {
    console.error('the player state could not be read', error);
  }
  void measure();

  const offPlayhead = subscribePlayhead((event) => {
    const next = withPlayhead(base, event);
    if (next !== base) {
      hold(next);
    }
  });

  const off = await pb.collection<PlaybackState>('playback_state').subscribe('*', (event) => {
    if (event.action === 'delete') {
      apply(nothing);
      return;
    }
    apply(fromRecord(event.record));
  });

  // A topic added while the SDK's connection is still sending its first list
  // is kept locally and never sent (pocketbase 0.26.9): the page then hears
  // nothing of the record, and every other device's playhead stands still on
  // it. Asking the SDK to send its list again costs nothing when nothing was
  // missed, since it only sends what it has not sent.
  const realtime: unknown = pb.realtime;
  if (realtime && typeof realtime === 'object' && 'submitSubscriptions' in realtime && typeof realtime.submitSubscriptions === 'function') {
    await realtime.submitSubscriptions();
  }
  // And what changed between the first read and the subscription is read now.
  void refresh();

  return () => {
    offPlayhead();
    off();
  };
}

/**
 * refresh reads the record again and says whether it managed to. The connection
 * that carries its changes can be away without saying so, and what is held is
 * then behind: a device taken out of the set while its tab was in the
 * background learns it here.
 *
 * An answer that anything overtook is dropped rather than applied. It describes
 * a record that has since moved on, and putting it back would undo whatever
 * moved it.
 */
export async function refresh(): Promise<boolean> {
  if (!watching) {
    return false;
  }

  const was = applied;
  try {
    const read = await playerClient.state();
    if (applied !== was) {
      return true;
    }
    apply(read);
    return true;
  } catch (error) {
    console.error('the player state could not be read again', error);
    return false;
  }
}

/**
 * subscribe starts watching the record once and keeps watching it. There is one
 * playback record for the whole page, and several hooks read it: stopping when
 * the last of them lets go would restart the whole thing, and what is being
 * read afresh each time, the moment one of them is replaced by another.
 */
export function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  if (!watching) {
    watching = watch();
  }

  return () => {
    listeners.delete(listener);
  };
}

export function snapshot(): PlayerState {
  return state;
}

export function empty(): PlayerState {
  return nothing;
}
