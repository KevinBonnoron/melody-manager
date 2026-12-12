import type { RecordModel } from 'pocketbase';
import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import i18n, { browserLanguage, LANGUAGE_CACHE_KEY, type Language, languageOf } from '@/i18n';
import { pb } from '@/lib/pocketbase';
import { readPreference, writePreference } from '@/lib/preference-cache';
import { saveQueue } from '@/lib/save-queue';

// An empty choice follows the browser.
export type LanguageChoice = Language | '';

// What the account stores for a deliberate "follow the browser", as opposed to never chosen.
const FOLLOW_BROWSER = 'browser';

const saveLanguage = saveQueue();

type LanguageProviderState = {
  language: LanguageChoice;
  setLanguage: (language: LanguageChoice) => void;
};

const LanguageProviderContext = createContext<LanguageProviderState>({ language: '', setLanguage: () => null });

function applyChoice(choice: LanguageChoice) {
  writePreference(LANGUAGE_CACHE_KEY, choice || null);
  void i18n.changeLanguage(choice || browserLanguage());
}

function readCache() {
  return languageOf(readPreference(LANGUAGE_CACHE_KEY));
}

function persist(id: string, choice: LanguageChoice) {
  saveLanguage(['language'], () => pb.collection('users').update(id, { language: choice || FOLLOW_BROWSER }, { requestKey: null })).catch(() => toast.error(i18n.t('Appearance.languageSaveError')));
}

// Before this was kept on the account, the detector cached the browser's own language
// in the same key, and nothing tells that apart from a choice. A cached language that
// differs from the browser's can only be a deliberate one; one that matches it is
// what the browser gives anyway, so it is not carried over to the account.
function cachedChoice(): Language | undefined {
  const cached = readCache();
  return cached !== browserLanguage() ? cached : undefined;
}

export function LanguageProvider({ children }: { children: React.ReactNode }) {
  const [language, setLanguageState] = useState<LanguageChoice>(() => readCache() ?? '');
  // Set while the startup read is in flight; a choice made meanwhile wins over its answer.
  const startupRead = useRef<{ chosen: boolean } | null>(null);

  useEffect(() => {
    const adopt = (record: RecordModel) => {
      const account: LanguageChoice | undefined = record.language === FOLLOW_BROWSER ? '' : languageOf(record.language);
      if (account !== undefined) {
        applyChoice(account);
        setLanguageState(account);
        return;
      }
      const cached = cachedChoice();
      applyChoice(cached ?? '');
      setLanguageState(cached ?? '');
      if (cached) {
        persist(record.id, cached);
      }
    };

    let signedIn = pb.authStore.isValid ? (pb.authStore.record?.id ?? '') : '';
    if (signedIn) {
      const read = { chosen: false };
      startupRead.current = read;
      pb.collection('users')
        .getOne(signedIn, { requestKey: null })
        .then((record) => {
          if (record.id === signedIn && startupRead.current === read && !read.chosen) {
            adopt(record);
          }
        })
        .catch(() => {})
        .finally(() => {
          if (startupRead.current === read) {
            startupRead.current = null;
          }
        });
    }

    return pb.authStore.onChange((token, record) => {
      if (!token || !record) {
        startupRead.current = null;
        if (signedIn) {
          applyChoice('');
          setLanguageState('');
        }
        signedIn = '';
        return;
      }
      if (record.id !== signedIn) {
        startupRead.current = null;
        signedIn = record.id;
        adopt(record);
      }
    });
  }, []);

  const setLanguage = (choice: LanguageChoice) => {
    if (startupRead.current) {
      startupRead.current.chosen = true;
    }
    setLanguageState(choice);
    applyChoice(choice);
    const id = pb.authStore.isValid ? pb.authStore.record?.id : undefined;
    if (id) {
      persist(id, choice);
    }
  };

  return <LanguageProviderContext.Provider value={{ language, setLanguage }}>{children}</LanguageProviderContext.Provider>;
}

export const useLanguage = () => useContext(LanguageProviderContext);
