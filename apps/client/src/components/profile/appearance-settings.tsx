import { Check, Monitor, Moon, RotateCcw, Sun } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MediaCard } from '@/components/library/media-card';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { accents, defaults, densities, skins } from '@/lib/preferences';
import { usePreferences } from '@/providers/PreferencesProvider';
import type { Skin } from '@/providers/ThemeProvider';
import { Choices, Setting } from './preferences';
import './appearance.css';

const modes = { light: Sun, dark: Moon, system: Monitor };
const albums = [
  { title: 'Daybreak', artist: 'Fjord', year: 2025 },
  { title: 'Circles', artist: 'Oran', year: 2024 },
  { title: 'Horizon', artist: 'Iris Lake', year: 2022 },
];

function ThemeSample({ skin }: { skin: Skin }) {
  return (
    <div className="theme-sample" aria-hidden="true">
      <div className="sample-row">
        {albums.map(({ title, artist, year }) => (
          <MediaCard key={title} skin={skin} kind="album" artwork={<div className={`sample-art ${title.toLowerCase()}`} />} title={title} subtitle={artist} details={year} />
        ))}
      </div>
    </div>
  );
}

export function AppearanceSettings() {
  const { t } = useTranslation();
  const { preferences, update } = usePreferences();
  const { theme, mode, accent, density } = preferences.appearance;
  const resetAppearance = () =>
    update({
      appearance: { accent: defaults.appearance.accent, density: defaults.appearance.density },
      library: { coverSize: defaults.library.coverSize },
      playback: defaults.playback,
    });
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-[13px] text-muted-foreground">{t('Appearance.intro')}</p>
        <Button size="sm" variant="ghost" className="text-xs text-muted-foreground" title={t('Appearance.resetHint')} onClick={resetAppearance}>
          <RotateCcw />
          {t('Appearance.reset')}
        </Button>
      </div>
      <div className="grid grid-cols-2 gap-2 sm:gap-4">
        {skins.map((id) => (
          <div key={id} className="theme-option relative grid grid-rows-[auto_1fr] overflow-hidden" data-skin={id} data-selected={id === theme}>
            <ThemeSample skin={id} />
            <div className="p-2.5 sm:px-4 sm:py-3">
              <div className="flex flex-wrap items-center justify-between gap-1">
                <button type="button" className="text-sm font-semibold after:absolute after:inset-0 focus-visible:outline-none sm:text-base" onClick={() => update({ appearance: { theme: id } })} aria-pressed={id === theme} aria-label={t(`Appearance.names.${id}`)} aria-describedby={`theme-${id}`}>
                  {t(`Appearance.names.${id}`)}
                </button>
                {id === theme && (
                  <span className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--ink-accent)]">
                    <Check className="size-3.5" strokeWidth={3} />
                    {t('Appearance.active')}
                  </span>
                )}
              </div>
              <p id={`theme-${id}`} className="mt-0.5 text-xs text-muted-foreground">
                {t(`Appearance.about.${id}`)}
              </p>
            </div>
          </div>
        ))}
      </div>
      <Card className="gap-0 divide-y py-0">
        <Choices
          label={t('Appearance.mode')}
          options={['light', 'dark', 'system']}
          value={mode}
          onChange={(mode) => update({ appearance: { mode } })}
          render={(mode) => {
            const Icon = modes[mode];
            return (
              <>
                <Icon className="size-3.5" />
                {t(`Appearance.${mode}`)}
              </>
            );
          }}
        />
        <Setting label={t('Appearance.colour')}>
          <div className="flex flex-wrap gap-2 sm:gap-3">
            {accents.map((value) => (
              <button
                type="button"
                key={value}
                data-accent={value}
                aria-label={t(`Appearance.accents.${value}`)}
                title={t(`Appearance.accents.${value}`)}
                aria-pressed={accent === value}
                onClick={() => update({ appearance: { accent: value } })}
                className="grid size-6 place-items-center rounded-full bg-primary text-primary-foreground ring-offset-2 ring-offset-card aria-pressed:ring-2 aria-pressed:ring-foreground sm:size-7"
              >
                {value === accent && <Check className="size-4" />}
              </button>
            ))}
          </div>
        </Setting>
        <Choices label={t('Appearance.density')} options={densities} value={density} onChange={(density) => update({ appearance: { density } })} render={(id) => t(`Appearance.${id}`)} />
      </Card>
    </div>
  );
}
