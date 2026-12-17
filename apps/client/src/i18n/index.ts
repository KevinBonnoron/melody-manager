import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import { config } from '@/lib/config';
import { readPreference } from '@/lib/preference-cache';
import en from './locales/en.json';
import fr from './locales/fr.json';

export const LANGUAGES = ['en', 'fr'] as const;
export type Language = (typeof LANGUAGES)[number];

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

i18n.use(initReactI18next).init({
  resources,
  lng: languageOf(readPreference(LANGUAGE_CACHE_KEY)) ?? browserLanguage(),
  fallbackLng: 'en',
  debug: config.nodeEnv === 'development',

  interpolation: {
    escapeValue: false,
  },
});

export default i18n;
