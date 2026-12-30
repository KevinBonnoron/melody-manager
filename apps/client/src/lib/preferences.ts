import { z } from 'zod';
import { LANGUAGES } from '@/i18n';

export const accents = ['violet', 'fuchsia', 'rose', 'orange', 'amber', 'lime', 'emerald', 'cyan', 'sky'] as const;
export const progressShapes = ['bars', 'columns', 'wave', 'plain'] as const;
export const waveStyles = ['filled', 'stroked'] as const;

const sections = {
  appearance: z.object({
    mode: z.enum(['dark', 'light', 'system']),
    accent: z.enum(accents),
  }),
  playback: z.object({
    progressShape: z.enum(progressShapes),
    progressCursor: z.boolean(),
    waveStyle: z.enum(waveStyles),
  }),
  regional: z.object({ language: z.enum(['browser', ...LANGUAGES]) }),
};

export type Preferences = { [K in keyof typeof sections]: z.infer<(typeof sections)[K]> };
export type PreferencePatch = { [K in keyof Preferences]?: Partial<Preferences[K]> };

export const defaults: Preferences = {
  appearance: { mode: 'dark', accent: 'violet' },
  playback: { progressShape: 'bars', progressCursor: true, waveStyle: 'filled' },
  regional: { language: 'browser' },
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
    regional: { ...base.regional, ...patch.regional },
  };
}
