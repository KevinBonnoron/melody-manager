import type { RecordModel } from 'pocketbase';
import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import i18n, { browserLanguage, LANGUAGE_CACHE_KEY, type Language, languageOf } from '@/i18n';
import { pb } from '@/lib/pocketbase';
import { readPreference, writePreference } from '@/lib/preference-cache';
import { defaults, type PreferencePatch, type Preferences, parsePreferences, withPreferences } from '@/lib/preferences';
import { saveQueue } from '@/lib/save-queue';

const prefix = 'melody-manager-theme';
const cacheKeys = {
  appearance: { mode: prefix, accent: `${prefix}-accent` },
  playback: { progressShape: `${prefix}-progress`, progressCursor: `${prefix}-cursor`, waveStyle: `${prefix}-wave` },
  regional: { language: LANGUAGE_CACHE_KEY },
} satisfies { [K in keyof Preferences]: Record<keyof Preferences[K], string> };

function readCache() {
  const cached: Record<string, Record<string, unknown>> = {};
  for (const [section, keys] of Object.entries(cacheKeys)) {
    const values: Record<string, unknown> = {};
    for (const [field, key] of Object.entries(keys)) {
      const value = readPreference(key);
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

function exclude(patch: PreferencePatch, excluded: ReadonlySet<string>) {
  const result: PreferencePatch = {};
  for (const section of Object.keys(patch) as (keyof Preferences)[]) {
    const entries = Object.entries(patch[section] ?? {}).filter(([field]) => !excluded.has(`${section}.${field}`));
    if (entries.length) {
      result[section] = Object.fromEntries(entries);
    }
  }
  return result;
}

const queue = saveQueue();
function persist(id: string, preferences: PreferencePatch) {
  if (!Object.keys(preferences).length) {
    return;
  }
  queue(fields(preferences), () => pb.collection('users').update(id, { preferences }, { requestKey: null })).catch(() => toast.error(i18n.t(preferences.regional?.language ? 'Appearance.languageSaveError' : 'Appearance.saveError')));
}

type State = { preferences: Preferences; update: (patch: PreferencePatch) => void };
const PreferencesContext = createContext<State | null>(null);

export function PreferencesProvider({ children }: { children: React.ReactNode }) {
  const [preferences, setPreferences] = useState(() => withPreferences(defaults, readCache()));
  const pending = useRef<Set<string> | null>(null);
  const { language } = preferences.regional;
  useEffect(() => {
    void i18n.changeLanguage(language === 'browser' ? browserLanguage() : language);
  }, [language]);

  useEffect(() => {
    function adopt(record: RecordModel, keep = new Set<string>()) {
      const account = exclude(parsePreferences(record.preferences), keep);
      const cache = readCache();
      // Older versions also cached the detected language, without an explicit choice.
      if (cache.regional?.language === browserLanguage()) {
        delete cache.regional.language;
      }
      const imported = exclude(cache, new Set([...keep, ...fields(account)]));
      writeCache(imported);
      writeCache(account);
      setPreferences((current) => withPreferences(withPreferences(keep.size ? current : defaults, imported), account));
      persist(record.id, imported);
    }

    let signedIn = pb.authStore.isValid ? pb.authStore.record?.id : undefined;
    if (signedIn) {
      const keep = new Set<string>();
      pending.current = keep;
      pb.collection('users')
        .getOne(signedIn, { requestKey: null, fields: 'id,preferences' })
        .then((record) => {
          if (record.id === signedIn && pending.current === keep) {
            adopt(record, keep);
          }
        })
        .catch(() => {})
        .finally(() => {
          if (pending.current === keep) {
            pending.current = null;
          }
        });
    }

    const unsubscribe = pb.authStore.onChange((token, record) => {
      const id = token ? record?.id : undefined;
      if (id === signedIn) {
        return;
      }
      pending.current = null;
      signedIn = id;
      if (id && record) {
        adopt(record);
      } else {
        for (const keys of Object.values(cacheKeys)) {
          for (const key of Object.values(keys)) {
            writePreference(key, null);
          }
        }
        setPreferences(defaults);
      }
    });
    return () => {
      pending.current = null;
      unsubscribe();
    };
  }, []);

  const update = (patch: PreferencePatch) => {
    if (pending.current) {
      for (const field of fields(patch)) {
        pending.current.add(field);
      }
    }
    setPreferences((current) => withPreferences(current, patch));
    writeCache(patch);
    const id = pb.authStore.isValid && pb.authStore.record?.id;
    if (id) {
      persist(id, patch);
    }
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

export function useLanguage() {
  const {
    preferences: {
      regional: { language },
    },
    update,
  } = usePreferences();
  return {
    language: language === 'browser' ? '' : language,
    setLanguage: (choice: Language | '') => update({ regional: { language: choice || 'browser' } }),
  };
}
