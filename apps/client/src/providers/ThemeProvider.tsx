import { useEffect, useState } from 'react';
import { accents, type Preferences, progressShapes, waveStyles } from '@/lib/preferences';
import { usePreferences } from './PreferencesProvider';

const DARK = '(prefers-color-scheme: dark)';
export const ACCENTS = accents;
export type Accent = Preferences['appearance']['accent'];
export const PROGRESS_SHAPES = progressShapes;
export type ProgressShape = Preferences['playback']['progressShape'];
export const WAVE_STYLES = waveStyles;
export type WaveStyle = Preferences['playback']['waveStyle'];

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const {
    preferences: {
      appearance: { mode, accent },
    },
  } = usePreferences();
  const [systemDark, setSystemDark] = useState(() => window.matchMedia(DARK).matches);
  useEffect(() => {
    const query = window.matchMedia(DARK);
    const follow = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    query.addEventListener('change', follow);
    setSystemDark(query.matches);
    return () => query.removeEventListener('change', follow);
  }, []);

  const resolvedTheme = mode === 'system' ? (systemDark ? 'dark' : 'light') : mode;
  useEffect(() => {
    document.documentElement.dataset.accent = accent;
  }, [accent]);
  useEffect(() => {
    const root = document.documentElement;
    root.classList.add('disable-transitions');
    root.classList.remove('light', 'dark');
    root.classList.add(resolvedTheme);
    requestAnimationFrame(() => requestAnimationFrame(() => root.classList.remove('disable-transitions')));
  }, [resolvedTheme]);

  return children;
}

export function useTheme() {
  const {
    preferences: {
      appearance: { mode, accent },
      playback,
    },
    update,
  } = usePreferences();
  return {
    theme: mode,
    setTheme: (mode: Preferences['appearance']['mode']) => update({ appearance: { mode } }),
    accent,
    setAccent: (accent: Accent) => update({ appearance: { accent } }),
    ...playback,
    setProgressShape: (progressShape: ProgressShape) => update({ playback: { progressShape } }),
    setProgressCursor: (progressCursor: boolean) => update({ playback: { progressCursor } }),
    setWaveStyle: (waveStyle: WaveStyle) => update({ playback: { waveStyle } }),
  };
}
