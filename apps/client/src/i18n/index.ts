import i18n from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { initReactI18next } from 'react-i18next';
import { config } from '@/lib/config';
import en from './locales/en.json';
import fr from './locales/fr.json';

export const LANGUAGES = ['en', 'fr'] as const;
export type Language = (typeof LANGUAGES)[number];

// The detector reads this key; the language provider is the one that writes it.
export const LANGUAGE_CACHE_KEY = 'i18nextLng';

const resources = {
  en: {
    translation: en,
  },
  fr: {
    translation: fr,
  },
} satisfies Record<Language, unknown>;

export function languageOf(value: unknown): Language | undefined {
  const base = typeof value === 'string' ? value.toLowerCase().split('-')[0] : '';
  return LANGUAGES.find((language) => language === base);
}

export function browserLanguage(): Language {
  for (const tag of navigator.languages?.length ? navigator.languages : [navigator.language]) {
    const language = languageOf(tag);
    if (language) {
      return language;
    }
  }
  return 'en';
}

i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng: 'en',
    debug: config.nodeEnv === 'development',

    interpolation: {
      escapeValue: false,
    },

    // The detector never writes the cache: it holds a language somebody chose, not the
    // browser's own, which is what lets the account tell the two apart.
    detection: {
      order: ['localStorage', 'navigator', 'htmlTag'],
      caches: [],
    },
  });

export default i18n;
