import { z } from 'zod';
import { LANGUAGES } from '@/i18n';

export const skins = ['melody', 'studio', 'vinyl', 'prism'] as const;
export const modes = ['light', 'dark', 'system'] as const;
export const densities = ['auto', 'compact', 'comfortable'] as const;
export const coverSizes = ['auto', 'small', 'medium', 'large'] as const;
export const libraryTabs = ['all', 'artists', 'albums', 'playlists', 'tracks'] as const;
export const dateFormats = ['auto', 'dmy', 'mdy', 'iso'] as const;
export const accents = ['violet', 'fuchsia', 'rose', 'orange', 'amber', 'lime', 'emerald', 'cyan', 'sky'] as const;
export const progressShapes = ['bars', 'columns', 'wave', 'plain'] as const;
export const waveStyles = ['filled', 'stroked'] as const;

const sections = {
  appearance: z.object({
    theme: z.enum(skins),
    density: z.enum(densities),
    mode: z.enum(modes),
    accent: z.enum(accents),
  }),
  playback: z.object({
    progressShape: z.enum(['auto', ...progressShapes]),
    progressCursor: z.boolean(),
    waveStyle: z.enum(waveStyles),
  }),
  library: z.object({
    defaultTab: z.enum(libraryTabs),
    coverSize: z.enum(coverSizes),
    showMetadata: z.boolean(),
  }),
  regional: z.object({ language: z.enum(['browser', ...LANGUAGES]), dateFormat: z.enum(dateFormats) }),
  seen: z.object({ profileThemes: z.boolean(), askMelody: z.boolean(), askMelodySettings: z.boolean() }),
};

export type Preferences = { [K in keyof typeof sections]: z.infer<(typeof sections)[K]> };
export type PreferencePatch = { [K in keyof Preferences]?: Partial<Preferences[K]> };

export const defaults: Preferences = {
  appearance: { theme: 'melody', density: 'auto', mode: 'dark', accent: 'violet' },
  playback: { progressShape: 'auto', progressCursor: true, waveStyle: 'filled' },
  library: { defaultTab: 'all', coverSize: 'auto', showMetadata: true },
  regional: { language: 'browser', dateFormat: 'auto' },
  seen: { profileThemes: true, askMelody: true, askMelodySettings: true },
};

export function parsePreferences(input: unknown): PreferencePatch {
  if (!input || typeof input !== 'object') {
    return {};
  }
  const patch: PreferencePatch = {};
  for (const section of Object.keys(sections) as (keyof Preferences)[]) {
    const values: unknown = Reflect.get(input, section);
    if (!values || typeof values !== 'object') {
      continue;
    }
    for (const [field, schema] of Object.entries(sections[section].shape)) {
      if (!(field in values)) {
        continue;
      }
      const result = schema.safeParse(Reflect.get(values, field));
      if (result.success) {
        patch[section] ??= {};
        Object.assign(patch[section], { [field]: result.data });
      }
    }
  }
  return patch;
}

export function withPreferences(base: Preferences, patch: PreferencePatch): Preferences {
  return {
    appearance: { ...base.appearance, ...patch.appearance },
    playback: { ...base.playback, ...patch.playback },
    library: { ...base.library, ...patch.library },
    regional: { ...base.regional, ...patch.regional },
    seen: { ...base.seen, ...patch.seen },
  };
}
