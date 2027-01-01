let settable = false;
let asked = false;
const listeners = new Set<() => void>();

/**
 * holdsVolume says whether an element stays at the level it is given. iOS
 * leaves the level to the device's own buttons: it takes the value, then puts
 * it back a moment later, so it is only read once that moment has passed.
 */
export function holdsVolume(create: () => Pick<HTMLAudioElement, 'volume'> = () => new Audio()): Promise<boolean> {
  const probe = create();
  probe.volume = 0.5;
  return new Promise((resolve) => setTimeout(() => resolve(probe.volume === 0.5), 50));
}

/** volumeSettable is false until the answer is known. */
export function volumeSettable(): boolean {
  return settable;
}

export function subscribeVolumeSettable(listener: () => void): () => void {
  listeners.add(listener);
  if (!asked) {
    asked = true;
    void holdsVolume().then((held) => {
      settable = held;
      for (const heard of listeners) {
        heard();
      }
    });
  }
  return () => listeners.delete(listener);
}
