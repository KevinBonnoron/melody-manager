interface Player<T> {
  snapshot: () => T;
  ensurePlayingHere: () => Promise<void>;
  give: (order: () => Promise<T>) => Promise<void>;
  refused: (error: unknown, whenLost: string) => void;
}

export function playerTransport<T extends { track: string }>({ snapshot, ensurePlayingHere, give, refused }: Player<T>) {
  return async function send(order: () => Promise<T>, whenLost: string, needsDevice = false): Promise<boolean> {
    try {
      if (needsDevice) {
        const { track } = snapshot();
        await ensurePlayingHere();
        if (snapshot().track !== track) {
          return false;
        }
      }
      await give(order);
      return true;
    } catch (error) {
      refused(error, whenLost);
      return false;
    }
  };
}
