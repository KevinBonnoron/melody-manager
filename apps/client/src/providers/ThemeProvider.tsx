import type { RecordModel } from 'pocketbase';
import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import i18n from '@/i18n';
import { pb } from '@/lib/pocketbase';
import { readPreference, writePreference } from '@/lib/preference-cache';
import { saveQueue } from '@/lib/save-queue';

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
const saveAppearance = saveQueue();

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

function defaults(theme: Theme): Appearance {
  return { theme, accent: 'violet', progressShape: 'bars', progressCursor: true, waveStyle: 'filled' };
}

function readCache(storageKey: string): Partial<Appearance> {
  return fromFields(Object.fromEntries(Object.entries(cacheKeys(storageKey)).map(([field, key]) => [field, readPreference(key)])));
}

function writeCache(storageKey: string, patch: Partial<Appearance>) {
  const keys = cacheKeys(storageKey);
  for (const [field, value] of Object.entries(toFields(patch))) {
    writePreference(keys[field as keyof Appearance], value);
  }
}

function clearCache(storageKey: string) {
  for (const key of Object.values(cacheKeys(storageKey))) {
    writePreference(key, null);
  }
}

function fromFields(record: Record<string, unknown>): Partial<Appearance> {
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

function persist(id: string, patch: Partial<Appearance>) {
  const keys = Object.keys(patch);
  if (keys.length > 0) {
    saveAppearance(keys, () => pb.collection('users').update(id, toFields(patch), { requestKey: null })).catch(() => toast.error(i18n.t('Appearance.saveError')));
  }
}

export function ThemeProvider({ children, defaultTheme = 'system', storageKey = 'melody-manager-theme', ...props }: ThemeProviderProps) {
  // The cache decides the first frame; the user record, once read, decides the rest.
  const [appearance, setAppearance] = useState<Appearance>(() => ({ ...defaults(defaultTheme), ...readCache(storageKey) }));
  // Choices made in one event build on each other, not on the render they started from.
  const latest = useRef(appearance);
  // Fields chosen here while the startup read is in flight; its answer must not undo them.
  const chosenDuringRead = useRef<Set<keyof Appearance> | null>(null);
  const { theme, accent, progressShape, progressCursor, waveStyle } = appearance;

  const apply = useCallback(
    (patch: Partial<Appearance>) => {
      latest.current = { ...latest.current, ...patch };
      setAppearance(latest.current);
      writeCache(storageKey, patch);
    },
    [storageKey],
  );

  useEffect(() => {
    const adopt = (record: RecordModel, keep: ReadonlySet<keyof Appearance> = new Set()) => {
      const chosen = Object.fromEntries(Object.entries(fromFields(record)).filter(([key]) => !keep.has(key as keyof Appearance))) as Partial<Appearance>;
      const cached = Object.fromEntries(Object.entries(readCache(storageKey)).filter(([key]) => !(key in chosen) && !keep.has(key as keyof Appearance))) as Partial<Appearance>;
      apply({ ...cached, ...chosen });
      persist(record.id, cached);
    };

    let signedIn = pb.authStore.isValid ? (pb.authStore.record?.id ?? '') : '';
    if (signedIn) {
      const keep = new Set<keyof Appearance>();
      chosenDuringRead.current = keep;
      pb.collection('users')
        .getOne(signedIn, { requestKey: null })
        .then((record) => {
          if (record.id === signedIn && chosenDuringRead.current === keep) {
            adopt(record, keep);
          }
        })
        .catch(() => {})
        .finally(() => {
          if (chosenDuringRead.current === keep) {
            chosenDuringRead.current = null;
          }
        });
    }

    return pb.authStore.onChange((token, record) => {
      if (!token || !record) {
        chosenDuringRead.current = null;
        if (signedIn) {
          clearCache(storageKey);
          latest.current = defaults(defaultTheme);
          setAppearance(latest.current);
        }
        signedIn = '';
        return;
      }
      if (record.id !== signedIn) {
        chosenDuringRead.current = null;
        signedIn = record.id;
        latest.current = defaults(defaultTheme);
        adopt(record);
      }
    });
  }, [storageKey, defaultTheme, apply]);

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
    chosenDuringRead.current?.add(key);
    const patch = { [key]: value };
    apply(patch);
    const id = pb.authStore.isValid ? pb.authStore.record?.id : undefined;
    if (id) {
      persist(id, patch);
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
