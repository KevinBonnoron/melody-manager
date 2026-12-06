import { useState } from 'react';
import type { Common } from './field-values';

export interface FieldState<T> {
  dirty: boolean;
  mixed: boolean;
  value: T | undefined;
}

type Value<D, K extends keyof D> = Required<D>[K];

export function useDraft<D extends object>(initial?: Partial<D>) {
  const [draft, setDraft] = useState<Partial<D>>(initial ?? {});

  const reset = <K extends keyof D>(key: K) =>
    setDraft((current) => {
      const next = { ...current };
      delete next[key];
      return next;
    });

  const force = <K extends keyof D>(key: K, value: Value<D, K>) => setDraft((current) => ({ ...current, [key]: value }));

  const change = <K extends keyof D>(key: K, value: Value<D, K>, original: Common<Value<D, K> | undefined>, equals: (a: Value<D, K>, b: Value<D, K>) => boolean = Object.is) => {
    if (!original.mixed && original.value !== undefined && equals(original.value, value)) {
      reset(key);
    } else {
      force(key, value);
    }
  };

  return {
    draft,
    dirtyCount: Object.keys(draft).length,
    reset,
    force,
    change,
    /** `change` for typed text and numbers: emptying a field whose records disagree means nothing was typed, so the change is dropped (`force` blanks them all). */
    typed: <K extends keyof D>(key: K, value: Value<D, K>, original: Common<Value<D, K> | undefined>) => {
      if (original.mixed && ((value as unknown) === null || (value as unknown) === '')) {
        reset(key);
      } else {
        change(key, value, original);
      }
    },
    read: <K extends keyof D>(key: K, original: Common<Value<D, K> | undefined>): FieldState<Value<D, K>> => {
      const dirty = key in draft;
      return { dirty, mixed: !dirty && original.mixed, value: dirty ? (draft[key] as Value<D, K>) : original.mixed ? undefined : original.value };
    },
  };
}
