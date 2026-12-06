import type { SelectionKind } from './selection';
import { createStore } from './store';

export interface InspectorTarget {
  kind: SelectionKind;
  ids: string[];
  session: number;
  draft?: object;
}

interface PendingNavigation {
  proceed: () => void;
  reset: () => void;
}

interface InspectorState {
  target: InspectorTarget | null;
  dirty: number;
  askingToDiscard: boolean;
  navigation: PendingNavigation | null;
}

const closed: InspectorState = { target: null, dirty: 0, askingToDiscard: false, navigation: null };
const store = createStore<InspectorState>(closed);
let sessions = 0;

export const inspector = {
  /** `draft` starts the session with those edits already made. */
  open(kind: SelectionKind, ids: string[], draft?: object) {
    sessions += 1;
    store.set({ ...closed, target: { kind, ids, session: sessions, draft } });
  },
  /** Opens like `open`, but asks to discard first when the open draft has changes. */
  openGuarded(kind: SelectionKind, ids: string[], draft?: object) {
    if (store.get().dirty === 0) {
      inspector.open(kind, ids, draft);
    } else {
      inspector.blockNavigation({ proceed: () => inspector.open(kind, ids, draft), reset: () => {} });
    }
  },
  close() {
    store.set(closed);
  },
  setDirty(dirty: number) {
    store.set((state) => ({ ...state, dirty }));
  },
  hasChanges: () => store.get().dirty > 0,
  requestClose() {
    store.set((state) => (state.dirty > 0 ? { ...state, askingToDiscard: true } : closed));
  },
  /** Asks to discard the draft before a blocked navigation goes through. */
  blockNavigation(navigation: PendingNavigation) {
    store.set((state) => ({ ...state, askingToDiscard: true, navigation }));
  },
  keepEditing() {
    const { navigation } = store.get();
    store.set((state) => ({ ...state, askingToDiscard: false, navigation: null }));
    navigation?.reset();
  },
  discard() {
    const { navigation } = store.get();
    store.set(closed);
    navigation?.proceed();
  },
};

export const useInspectorState = () => store.useSelector((state) => state);
