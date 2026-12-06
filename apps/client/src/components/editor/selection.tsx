import { createContext, type ReactNode, useContext, useEffect, useId, useMemo } from 'react';
import { rangeBetween, toggleId, withIds } from './selection-logic';
import { createStore } from './store';

export type SelectionKind = 'track' | 'album' | 'artist';

interface SelectionState {
  mode: boolean;
  /** Entered from a menu: the mode stays on with nothing selected. Entered by picking an item, it ends with the last one. */
  pinned: boolean;
  kind: SelectionKind | null;
  ids: string[];
  anchor: string | null;
  scopes: ReadonlyMap<string, { kind: SelectionKind; order: readonly string[] }>;
}

const store = createStore<SelectionState>({ mode: false, pinned: false, kind: null, ids: [], anchor: null, scopes: new Map() });

const update = (fn: (state: SelectionState) => SelectionState) =>
  store.set((state) => {
    const next = fn(state);
    return next.mode && !next.pinned && next.ids.length === 0 ? { ...next, mode: false } : next;
  });

function shownBy(state: SelectionState, kind: SelectionKind): string[] {
  const shown = new Set<string>();
  for (const scope of state.scopes.values()) {
    if (scope.kind === kind) {
      for (const id of scope.order) {
        shown.add(id);
      }
    }
  }
  return [...shown];
}

function listed(kind: SelectionKind, ids: string[], anchor: string | null): Pick<SelectionState, 'kind' | 'ids' | 'anchor'> {
  return ids.length === 0 ? { kind: null, ids: [], anchor: null } : { kind, ids, anchor };
}

const idSets = new WeakMap<string[], Set<string>>();
function idSet(ids: string[]): Set<string> {
  let set = idSets.get(ids);
  if (!set) {
    set = new Set(ids);
    idSets.set(ids, set);
  }
  return set;
}

export const selection = {
  get: store.get,
  pick(kind: SelectionKind, id: string, order: readonly string[] | null, shiftKey: boolean) {
    if (shiftKey && order) {
      selection.range(kind, id, order);
    } else {
      selection.toggle(kind, id);
    }
  },
  /** Starts a selection from an item (long press, or its hover checkbox) without going through the menu. */
  begin(kind: SelectionKind, id: string) {
    store.set((state) => (state.mode ? state : { ...state, mode: true, pinned: false, ...listed(kind, [id], id) }));
  },
  /** Starts a selection with every shown item of `kind`, ending like one started from an item. */
  beginAll(kind: SelectionKind) {
    update((state) => {
      if (state.mode) {
        return state;
      }
      const ids = shownBy(state, kind);
      return { ...state, mode: true, pinned: false, ...listed(kind, ids, ids[0] ?? null) };
    });
  },
  toggle(kind: SelectionKind, id: string) {
    update((state) => {
      const ids = state.kind === kind ? toggleId(state.ids, id) : [id];
      return { ...state, ...listed(kind, ids, id) };
    });
  },
  range(kind: SelectionKind, id: string, order: readonly string[]) {
    update((state) => {
      if (state.kind !== kind || state.anchor === null) {
        const ids = state.kind === kind ? toggleId(state.ids, id) : [id];
        return { ...state, ...listed(kind, ids, id) };
      }
      return { ...state, ids: withIds(state.ids, rangeBetween(order, state.anchor, id)) };
    });
  },
  selectAll(kind?: SelectionKind) {
    update((state) => {
      const target = kind ?? state.kind ?? [...state.scopes.values()][0]?.kind;
      if (!target) {
        return state;
      }
      const ids = shownBy(state, target);
      return { ...state, ...listed(target, ids, ids[0] ?? null) };
    });
  },
  clear() {
    update((state) => ({ ...state, kind: null, ids: [], anchor: null }));
  },
  enterMode() {
    store.set((state) => ({ ...state, mode: true, pinned: true }));
  },
  exitMode() {
    store.set((state) => ({ ...state, mode: false, pinned: false, kind: null, ids: [], anchor: null }));
  },
  retain(kind: SelectionKind, existing: { has: (id: string) => boolean }) {
    update((state) => {
      if (state.kind !== kind || state.ids.every((id) => existing.has(id))) {
        return state;
      }
      const ids = state.ids.filter((id) => existing.has(id));
      return { ...state, ...listed(kind, ids, state.anchor !== null && existing.has(state.anchor) ? state.anchor : (ids[0] ?? null)) };
    });
  },
  setScope(scopeId: string, kind: SelectionKind, order: readonly string[]) {
    update((state) => {
      const scopes = new Map(state.scopes).set(scopeId, { kind, order });
      const next = { ...state, scopes };
      if (state.kind !== kind) {
        return next;
      }
      const shown = new Set(shownBy(next, kind));
      const ids = state.ids.filter((id) => shown.has(id));
      return ids.length === state.ids.length ? next : { ...next, ...listed(kind, ids, state.anchor !== null && shown.has(state.anchor) ? state.anchor : (ids[0] ?? null)) };
    });
  },
  removeScope(scopeId: string) {
    store.set((state) => {
      const scopes = new Map(state.scopes);
      scopes.delete(scopeId);
      return { ...state, scopes };
    });
  },
};

export function useSelection(): Pick<SelectionState, 'kind' | 'ids'> & { total: number } {
  const kind = store.useSelector((state) => state.kind);
  const ids = store.useSelector((state) => state.ids);
  const total = store.useSelector((state) => (state.kind === null ? 0 : shownBy(state, state.kind).length));
  return { kind, ids, total };
}

/** The kind of the first list on the page, what "select all" reaches when nothing is selected yet. */
export function usePageKind(): SelectionKind | null {
  return store.useSelector((state) => [...state.scopes.values()][0]?.kind ?? null);
}

export function useSelectionMode(): boolean {
  return store.useSelector((state) => state.mode);
}

export function inSelectionMode(): boolean {
  return store.get().mode;
}

const OrderContext = createContext<readonly string[] | null>(null);

export function SelectionScope({ kind, order, children }: { kind: SelectionKind; order: readonly string[]; children: ReactNode }) {
  const key = order.join(',');
  const stable = useMemo(() => (key === '' ? [] : key.split(',')), [key]);
  const scopeId = useId();
  useEffect(() => {
    selection.setScope(scopeId, kind, stable);
    return () => selection.removeScope(scopeId);
  }, [scopeId, kind, stable]);

  return <OrderContext.Provider value={stable}>{children}</OrderContext.Provider>;
}

export function useSelectionOrder(): readonly string[] | null {
  return useContext(OrderContext);
}

export function useIsSelected(kind: SelectionKind, id: string): boolean {
  return store.useSelector((state) => state.kind === kind && idSet(state.ids).has(id));
}
