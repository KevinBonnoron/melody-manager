import type { RecordModel } from 'pocketbase';
import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import i18n, { browserLanguage, LANGUAGE_CACHE_KEY, languageOf } from '@/i18n';
import { pb } from '@/lib/pocketbase';
import { readPreference, writePreference } from '@/lib/preference-cache';
import { defaults, type PreferencePatch, type Preferences, parsePreferences, withPreferences } from '@/lib/preferences';
import { saveQueue } from '@/lib/save-queue';

const prefix = 'melody-manager-theme';
const pendingLanguage = `${LANGUAGE_CACHE_KEY}:pending`;
const cacheKeys = {
  appearance: { mode: prefix, accent: `${prefix}-accent`, theme: `${prefix}-skin`, density: `${prefix}-density` },
  playback: { progressShape: `${prefix}-progress`, progressCursor: `${prefix}-cursor`, waveStyle: `${prefix}-wave` },
  library: { defaultTab: `${prefix}-library-tab`, coverSize: `${prefix}-cover-size`, showMetadata: `${prefix}-metadata` },
  regional: { language: LANGUAGE_CACHE_KEY, dateFormat: `${prefix}-date-format` },
} satisfies { [K in Exclude<keyof Preferences, 'seen'>]: Record<keyof Preferences[K], string> };

function readCache() {
  const cached: Record<string, Record<string, unknown>> = {};
  for (const [section, keys] of Object.entries(cacheKeys)) {
    const values: Record<string, unknown> = {};
    for (const [field, key] of Object.entries(keys)) {
      const value = readPreference(key, key === LANGUAGE_CACHE_KEY ? browserLanguage() : undefined);
      if (value !== null) {
        values[field] = value === 'on' ? true : value === 'off' ? false : value;
      }
    }
    cached[section] = values;
  }
  cached.regional.language = languageOf(cached.regional.language);
  return parsePreferences(cached);
}

function writeCache(patch: PreferencePatch) {
  for (const section of Object.keys(patch) as (keyof Preferences)[]) {
    if (section === 'seen') {
      continue;
    }
    const keys: Record<string, string> = cacheKeys[section];
    for (const [field, value] of Object.entries(patch[section] ?? {})) {
      const encoded = typeof value === 'boolean' ? (value ? 'on' : 'off') : value;
      writePreference(keys[field], encoded === 'browser' ? null : encoded);
    }
  }
}

function fields(patch: PreferencePatch) {
  return Object.entries(patch).flatMap(([section, values]) => Object.keys(values).map((field) => `${section}.${field}`));
}

function exclude(patch: PreferencePatch, excluded: Pick<ReadonlySet<string>, 'has'>) {
  const result: PreferencePatch = {};
  for (const section of Object.keys(patch) as (keyof Preferences)[]) {
    const entries = Object.entries(patch[section] ?? {}).filter(([field]) => !excluded.has(`${section}.${field}`));
    if (entries.length) {
      result[section] = Object.fromEntries(entries);
    }
  }
  return result;
}

function connect(record: RecordModel, signedInNow: boolean, apply: (patch: PreferencePatch, reset: boolean) => void) {
  const { id } = record;
  const users = pb.collection('users');
  const queue = saveQueue();
  const pending = new Map<string, Promise<RecordModel>>();
  let latest: RecordModel | undefined;
  let closed = false;

  function persist(preferences: PreferencePatch) {
    const keys = fields(preferences);
    if (!keys.length) {
      return;
    }
    if (preferences.regional?.language) {
      writePreference(pendingLanguage, preferences.regional.language);
    }
    const save = queue(keys, () => users.update(id, { preferences }, { requestKey: null }));
    for (const key of keys) {
      pending.set(key, save);
    }
    void save
      .catch(() => null)
      .then((saved) => {
        if (closed) {
          return;
        }
        for (const key of keys) {
          if (pending.get(key) === save) {
            pending.delete(key);
            if (saved && key === 'regional.language' && readPreference(pendingLanguage) === preferences.regional?.language) {
              writePreference(pendingLanguage, null);
            }
          }
        }
        if (saved) {
          receive(saved);
        } else {
          toast.error(i18n.t(preferences.regional?.language ? 'Appearance.languageSaveError' : 'Appearance.saveError'));
        }
      });
  }

  function receive(next: RecordModel) {
    if (closed) {
      return;
    }
    const first = !latest;
    if (!latest || next.updated >= latest.updated) {
      latest = next;
    }
    const account = exclude(parsePreferences(latest.preferences), pending);
    if (!first) {
      apply(account, false);
      return;
    }
    const imported = exclude(readCache(), new Set([...pending.keys(), ...fields(account)]));
    const choice = readPreference(pendingLanguage);
    const language = choice === 'browser' ? choice : languageOf(choice);
    if (language && !pending.has('regional.language')) {
      imported.regional ??= {};
      imported.regional.language = language;
      delete account.regional?.language;
    }
    apply(account, pending.size === 0);
    if (Object.keys(imported).length) {
      apply(imported, false);
      persist(imported);
    }
  }

  if (signedInNow) {
    receive(record);
  }
  const projection = 'id,updated,preferences';
  const subscription = users.subscribe(
    id,
    (event) => {
      if (event.action === 'update') {
        receive(event.record);
      }
    },
    { fields: projection },
  );
  // Read after subscribing so edits made while the stream connects aren't missed.
  void subscription
    .catch(() => undefined)
    .then(() => {
      if (!closed) {
        void users
          .getOne(id, { requestKey: null, fields: projection })
          .then(receive)
          .catch(() => {});
      }
    });
  return {
    id,
    persist,
    close() {
      closed = true;
      void subscription.then((stop) => stop()).catch(() => {});
    },
  };
}

type State = { preferences: Preferences; update: (patch: PreferencePatch) => void };
const PreferencesContext = createContext<State | null>(null);

export function PreferencesProvider({ children }: { children: React.ReactNode }) {
  const [preferences, setPreferences] = useState(() => withPreferences(defaults, readCache()));
  const session = useRef<ReturnType<typeof connect> | null>(null);
  const { language } = preferences.regional;
  useEffect(() => {
    void i18n.changeLanguage(language === 'browser' ? browserLanguage() : language);
  }, [language]);

  useEffect(() => {
    function apply(patch: PreferencePatch, reset: boolean) {
      writeCache(patch);
      setPreferences((current) => withPreferences(reset ? defaults : current, patch));
    }

    if (pb.authStore.isValid && pb.authStore.record) {
      session.current = connect(pb.authStore.record, false, apply);
    }
    const unsubscribe = pb.authStore.onChange((token, record) => {
      const id = token ? record?.id : undefined;
      if (id === session.current?.id) {
        return;
      }
      session.current?.close();
      session.current = null;
      if (id && record) {
        session.current = connect(record, true, apply);
      } else {
        writePreference(pendingLanguage, null);
        for (const keys of Object.values(cacheKeys)) {
          for (const key of Object.values(keys)) {
            writePreference(key, null);
          }
        }
        setPreferences(defaults);
      }
    });
    return () => {
      session.current?.close();
      session.current = null;
      unsubscribe();
    };
  }, []);

  const update = (patch: PreferencePatch) => {
    setPreferences((current) => withPreferences(current, patch));
    writeCache(patch);
    session.current?.persist(patch);
  };

  return <PreferencesContext.Provider value={{ preferences, update }}>{children}</PreferencesContext.Provider>;
}

export function usePreferences() {
  const value = useContext(PreferencesContext);
  if (!value) {
    throw new Error('usePreferences requires a PreferencesProvider');
  }
  return value;
}
