interface Held<T> {
  /** Changes each time a whole state lands, whoever sent it. */
  version: () => number;
  /** Whether what is held already says the same as an answer. */
  agrees: (answer: T) => boolean;
  read: () => Promise<T>;
}

const TRIES = 3;

/**
 * latestAnswer gives an order and returns the state to hold afterwards, or null
 * to keep the one held. Another state landing while the answer was on its way
 * may be newer or older than it, and nothing in either says which: when they
 * differ the record is read again rather than guessing, or a late answer would
 * bring back a queue cleared since.
 */
export async function latestAnswer<T>(order: () => Promise<T>, held: Held<T>): Promise<T | null> {
  let was = held.version();
  let answer = await order();
  for (let tries = 0; held.version() !== was && !held.agrees(answer); tries++) {
    if (tries === TRIES) {
      return null;
    }
    was = held.version();
    try {
      answer = await held.read();
    } catch (error) {
      console.error('the player state could not be read after an order', error);
      return null;
    }
  }
  return answer;
}
