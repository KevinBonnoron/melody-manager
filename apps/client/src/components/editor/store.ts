import { useSyncExternalStore } from 'react';

export function createStore<S>(initial: S) {
  let state = initial;
  const listeners = new Set<() => void>();
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  };

  return {
    get: () => state,
    set(next: S | ((current: S) => S)) {
      const value = typeof next === 'function' ? (next as (current: S) => S)(state) : next;
      if (Object.is(value, state)) {
        return;
      }
      state = value;
      for (const listener of listeners) {
        listener();
      }
    },
    /** `selector` must return a primitive or a part of the state replaced on change. The name must look like a hook (`use` + capital) or the React Compiler memoizes the call and skips it. */
    useSelector: <T>(selector: (current: S) => T): T => useSyncExternalStore(subscribe, () => selector(state)),
  };
}
