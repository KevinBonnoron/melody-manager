import type { RecordModel } from 'pocketbase';
import { createContext, useContext, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import i18n, { browserLanguage, LANGUAGE_CACHE_KEY, type Language, languageOf } from '@/i18n';
import { pb } from '@/lib/pocketbase';

// An empty choice follows the browser.
export type LanguageChoice = Language | '';

type LanguageProviderState = {
  language: LanguageChoice;
  setLanguage: (language: LanguageChoice) => void;
};

const LanguageProviderContext = createContext<LanguageProviderState>({ language: '', setLanguage: () => null });

function applyChoice(choice: LanguageChoice) {
  if (choice) {
    localStorage.setItem(LANGUAGE_CACHE_KEY, choice);
  } else {
    localStorage.removeItem(LANGUAGE_CACHE_KEY);
  }
  void i18n.changeLanguage(choice || undefined);
}

// Before this was kept on the account, the detector cached the browser's own language
// in the same key, and nothing tells that apart from a choice. A cached language that
// differs from the browser's can only be a deliberate one; one that matches it is
// what the browser gives anyway, so it is not carried over to the account.
function cachedChoice(): Language | undefined {
  const cached = languageOf(localStorage.getItem(LANGUAGE_CACHE_KEY));
  return cached !== browserLanguage() ? cached : undefined;
}

export function LanguageProvider({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation();
  const [language, setLanguageState] = useState<LanguageChoice>(() => languageOf(localStorage.getItem(LANGUAGE_CACHE_KEY)) ?? '');

  useEffect(() => {
    const adopt = (record: RecordModel) => {
      const account = languageOf(record.language);
      const next = account ?? cachedChoice();
      if (next) {
        applyChoice(next);
      }
      setLanguageState(next ?? '');
      if (next && !account) {
        pb.collection('users')
          .update(record.id, { language: next }, { requestKey: null })
          .catch(() => {});
      }
    };

    let signedIn = pb.authStore.isValid ? (pb.authStore.record?.id ?? '') : '';
    if (signedIn) {
      pb.collection('users')
        .getOne(signedIn, { requestKey: null })
        .then((record) => {
          if (record.id === signedIn) {
            adopt(record);
          }
        })
        .catch(() => {});
    }

    return pb.authStore.onChange((token, record) => {
      if (!token || !record) {
        if (signedIn) {
          applyChoice('');
          setLanguageState('');
        }
        signedIn = '';
        return;
      }
      if (record.id !== signedIn) {
        signedIn = record.id;
        adopt(record);
      }
    });
  }, []);

  const setLanguage = (choice: LanguageChoice) => {
    setLanguageState(choice);
    applyChoice(choice);
    const id = pb.authStore.isValid ? pb.authStore.record?.id : undefined;
    if (id) {
      pb.collection('users')
        .update(id, { language: choice }, { requestKey: null })
        .catch(() => toast.error(t('Appearance.languageSaveError')));
    }
  };

  return <LanguageProviderContext.Provider value={{ language, setLanguage }}>{children}</LanguageProviderContext.Provider>;
}

export const useLanguage = () => useContext(LanguageProviderContext);
