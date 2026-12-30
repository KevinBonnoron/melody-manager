import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import type { SelectionKind } from './selection';
import { createStore } from './store';

interface InspectorTarget {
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
  navigation: PendingNavigation | null;
}

const closed: InspectorState = { target: null, dirty: 0, navigation: null };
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
    if (!inspector.hasChanges()) {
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
  blockNavigation(navigation: PendingNavigation) {
    store.set((state) => ({ ...state, navigation }));
  },
  keepEditing() {
    const { navigation } = store.get();
    store.set((state) => ({ ...state, navigation: null }));
    navigation?.reset();
  },
  discard() {
    const { navigation } = store.get();
    store.set(closed);
    navigation?.proceed();
  },
};

export const useInspectorState = () => store.useSelector((state) => state);

export function useInspectorForm(count: number) {
  const { t } = useTranslation();
  const navigation = store.useSelector((state) => state.navigation);
  useEffect(() => inspector.setDirty(count), [count]);

  return {
    dirty: count > 0,
    submitLabel: count > 0 ? t('Editor.saveCount', { count }) : undefined,
    onClose: inspector.close,
    discardRequest: navigation ? { proceed: inspector.discard, reset: inspector.keepEditing } : undefined,
  };
}
