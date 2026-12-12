import type { RecordModel } from 'pocketbase';
import { createContext, useContext, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { pb } from '@/lib/pocketbase';

const THEMES = ['dark', 'light', 'system'] as const;
type Theme = (typeof THEMES)[number];

type Resolved = 'dark' | 'light';

const DARK = '(prefers-color-scheme: dark)';

export const ACCENTS = ['violet', 'fuchsia', 'rose', 'orange', 'amber', 'lime', 'emerald', 'cyan', 'sky'] as const;
export type Accent = (typeof ACCENTS)[number];

export const PROGRESS_SHAPES = ['bars', 'columns', 'wave', 'plain'] as const;
export type ProgressShape = (typeof PROGRESS_SHAPES)[number];

export const WAVE_STYLES = ['filled', 'stroked'] as const;
export type WaveStyle = (typeof WAVE_STYLES)[number];

type ThemeProviderProps = {
  children: React.ReactNode;
  defaultTheme?: Theme;
  storageKey?: string;
};

type ThemeProviderState = {
  theme: Theme;
  resolvedTheme: Resolved;
  setTheme: (theme: Theme) => void;
  accent: Accent;
  setAccent: (accent: Accent) => void;
  progressShape: ProgressShape;
  setProgressShape: (shape: ProgressShape) => void;
  progressCursor: boolean;
  setProgressCursor: (shown: boolean) => void;
  waveStyle: WaveStyle;
  setWaveStyle: (style: WaveStyle) => void;
};

const initialState: ThemeProviderState = {
  theme: 'system',
  resolvedTheme: 'dark',
  setTheme: () => null,
  accent: 'violet',
  setAccent: () => null,
  progressShape: 'bars',
  setProgressShape: () => null,
  progressCursor: true,
  setProgressCursor: () => null,
  waveStyle: 'filled',
  setWaveStyle: () => null,
};

const ThemeProviderContext = createContext<ThemeProviderState>(initialState);

type Appearance = {
  theme: Theme;
  accent: Accent;
  progressShape: ProgressShape;
  progressCursor: boolean;
  waveStyle: WaveStyle;
};

type AppearanceFields = {
  theme?: Theme;
  accent?: Accent;
  progressShape?: ProgressShape;
  progressCursor?: 'on' | 'off';
  waveStyle?: WaveStyle;
};

function oneOf<T extends string>(values: readonly T[], value: unknown): T | undefined {
  return values.includes(value as T) ? (value as T) : undefined;
}

function cursorOf(value: unknown): boolean | undefined {
  return value === 'on' ? true : value === 'off' ? false : undefined;
}

function cacheKeys(storageKey: string) {
  return {
    theme: storageKey,
    accent: `${storageKey}-accent`,
    progressShape: `${storageKey}-progress`,
    progressCursor: `${storageKey}-cursor`,
    waveStyle: `${storageKey}-wave`,
  } satisfies Record<keyof Appearance, string>;
}

function readCache(storageKey: string, defaultTheme: Theme): Appearance {
  const keys = cacheKeys(storageKey);
  return {
    theme: oneOf(THEMES, localStorage.getItem(keys.theme)) ?? defaultTheme,
    accent: oneOf(ACCENTS, localStorage.getItem(keys.accent)) ?? 'violet',
    progressShape: oneOf(PROGRESS_SHAPES, localStorage.getItem(keys.progressShape)) ?? 'bars',
    progressCursor: cursorOf(localStorage.getItem(keys.progressCursor)) ?? true,
    waveStyle: oneOf(WAVE_STYLES, localStorage.getItem(keys.waveStyle)) ?? 'filled',
  };
}

function writeCache(storageKey: string, appearance: Appearance) {
  const fields = toFields(appearance);
  for (const [name, key] of Object.entries(cacheKeys(storageKey))) {
    localStorage.setItem(key, fields[name as keyof Appearance] as string);
  }
}

function clearCache(storageKey: string) {
  for (const key of Object.values(cacheKeys(storageKey))) {
    localStorage.removeItem(key);
  }
}

function fromFields(record: RecordModel): Partial<Appearance> {
  const chosen: Partial<Appearance> = {
    theme: oneOf(THEMES, record.theme),
    accent: oneOf(ACCENTS, record.accent),
    progressShape: oneOf(PROGRESS_SHAPES, record.progressShape),
    progressCursor: cursorOf(record.progressCursor),
    waveStyle: oneOf(WAVE_STYLES, record.waveStyle),
  };
  return Object.fromEntries(Object.entries(chosen).filter(([, value]) => value !== undefined)) as Partial<Appearance>;
}

function toFields(appearance: Partial<Appearance>): AppearanceFields {
  const { progressCursor, ...rest } = appearance;
  return progressCursor === undefined ? rest : { ...rest, progressCursor: progressCursor ? 'on' : 'off' };
}

export function ThemeProvider({ children, defaultTheme = 'system', storageKey = 'melody-manager-theme', ...props }: ThemeProviderProps) {
  const { t } = useTranslation();
  // The cache decides the first frame; the user record, once read, decides the rest.
  const [appearance, setAppearance] = useState<Appearance>(() => readCache(storageKey, defaultTheme));
  const { theme, accent, progressShape, progressCursor, waveStyle } = appearance;

  useEffect(() => {
    const adopt = (record: RecordModel) => {
      const chosen = fromFields(record);
      const next = { ...readCache(storageKey, defaultTheme), ...chosen };
      writeCache(storageKey, next);
      setAppearance(next);
      const unchosen = Object.fromEntries(Object.entries(next).filter(([key]) => !(key in chosen))) as Partial<Appearance>;
      if (Object.keys(unchosen).length > 0) {
        pb.collection('users')
          .update(record.id, toFields(unchosen), { requestKey: null })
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
          clearCache(storageKey);
          setAppearance(readCache(storageKey, defaultTheme));
        }
        signedIn = '';
        return;
      }
      if (record.id !== signedIn) {
        signedIn = record.id;
        adopt(record);
      }
    });
  }, [storageKey, defaultTheme]);

  useEffect(() => {
    window.document.documentElement.dataset.accent = accent;
  }, [accent]);
  const [systemDark, setSystemDark] = useState(() => window.matchMedia(DARK).matches);
  useEffect(() => {
    const query = window.matchMedia(DARK);
    const follow = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    query.addEventListener('change', follow);
    setSystemDark(query.matches);
    return () => {
      query.removeEventListener('change', follow);
    };
  }, []);

  const resolved: Resolved = theme === 'system' ? (systemDark ? 'dark' : 'light') : theme;

  useEffect(() => {
    const root = window.document.documentElement;
    root.classList.add('disable-transitions');
    root.classList.remove('light', 'dark');
    root.classList.add(resolved);

    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        root.classList.remove('disable-transitions');
      });
    });
  }, [resolved]);

  const choose = <K extends keyof Appearance>(key: K, value: Appearance[K]) => {
    const next = { ...appearance, [key]: value };
    writeCache(storageKey, next);
    setAppearance(next);
    const id = pb.authStore.isValid ? pb.authStore.record?.id : undefined;
    if (id) {
      pb.collection('users')
        .update(id, toFields({ [key]: value }), { requestKey: null })
        .catch(() => toast.error(t('Appearance.saveError')));
    }
  };

  const value = {
    theme,
    resolvedTheme: resolved,
    setTheme: (theme: Theme) => choose('theme', theme),
    accent,
    setAccent: (accent: Accent) => choose('accent', accent),
    progressShape,
    setProgressShape: (shape: ProgressShape) => choose('progressShape', shape),
    progressCursor,
    setProgressCursor: (shown: boolean) => choose('progressCursor', shown),
    waveStyle,
    setWaveStyle: (style: WaveStyle) => choose('waveStyle', style),
  };

  return (
    <ThemeProviderContext.Provider {...props} value={value}>
      {children}
    </ThemeProviderContext.Provider>
  );
}

export const useTheme = () => {
  const context = useContext(ThemeProviderContext);
  if (context === undefined) {
    throw new Error('useTheme must be used within a ThemeProvider');
  }

  return context;
};
