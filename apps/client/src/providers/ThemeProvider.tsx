import { useEffect, useState } from 'react';
import type { Preferences, progressShapes } from '@/lib/preferences';
import { usePreferences } from './PreferencesProvider';

const DARK = '(prefers-color-scheme: dark)';
export type Skin = Preferences['appearance']['theme'];
export type LibraryTab = Preferences['library']['defaultTab'];
export type ProgressShape = (typeof progressShapes)[number];
export type WaveStyle = Preferences['playback']['waveStyle'];

const defaultProgress: Record<Skin, ProgressShape> = { melody: 'bars', studio: 'columns', vinyl: 'plain', prism: 'wave' };

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const { preferences } = usePreferences();
  const {
    appearance: { mode, accent, theme, density },
    library: { coverSize, showMetadata },
  } = preferences;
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
    const { dataset } = document.documentElement;
    dataset.accent = accent;
    dataset.skin = theme;
    dataset.density = density;
    dataset.coverSize = coverSize;
    dataset.metadata = showMetadata ? 'show' : 'hide';
  }, [accent, theme, density, coverSize, showMetadata]);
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
    preferences: { appearance, playback, library, regional },
  } = usePreferences();
  return {
    skin: appearance.theme,
    progressCursor: playback.progressCursor,
    waveStyle: playback.waveStyle,
    progressShape: playback.progressShape === 'auto' ? defaultProgress[appearance.theme] : playback.progressShape,
    libraryTab: library.defaultTab,
    showMetadata: library.showMetadata,
    dateFormat: regional.dateFormat,
  };
}
