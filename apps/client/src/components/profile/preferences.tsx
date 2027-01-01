import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Card } from '@/components/ui/card';
import { Slider } from '@/components/ui/slider';
import { Switch } from '@/components/ui/switch';
import { useCanCrossfade, useCrossfade } from '@/hooks/use-up-next';
import { LANGUAGES } from '@/i18n';
import { CROSSFADE_MAX } from '@/lib/crossfade';
import { coverSizes, dateFormats, libraryTabs, progressShapes, waveStyles } from '@/lib/preferences';
import { usePreferences } from '@/providers/PreferencesProvider';
import { useTheme } from '@/providers/ThemeProvider';
import { LoudnessSettings } from './playback-settings';
import { ProgressShapePreview } from './progress-shape-preview';

export function Setting({ label, children, description }: { label: string; children: ReactNode; description?: string }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
      <div>
        <h3 className="text-sm font-medium">{label}</h3>
        {description && <p className="mt-1 text-xs text-muted-foreground">{description}</p>}
      </div>
      {children}
    </div>
  );
}

export function Choices<T extends string>({ label, options, value, onChange, render }: { label: string; options: readonly T[]; value: T; onChange: (choice: T) => void; render: (choice: T) => ReactNode }) {
  return (
    <Setting label={label}>
      <fieldset aria-label={label} className="flex min-w-0 flex-wrap gap-1 rounded-lg bg-muted p-1">
        {options.map((choice) => (
          <button
            type="button"
            className="inline-flex min-h-8 items-center justify-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-muted-foreground hover:text-foreground aria-pressed:bg-card aria-pressed:text-foreground aria-pressed:shadow-sm"
            key={choice}
            aria-pressed={choice === value}
            onClick={() => onChange(choice)}
          >
            {render(choice)}
          </button>
        ))}
      </fieldset>
    </Setting>
  );
}

function CrossfadeSetting() {
  const { t } = useTranslation();
  const [crossfade, setCrossfade] = useCrossfade();
  const length = crossfade > 0 ? t('Crossfade.seconds', { count: crossfade }) : t('Crossfade.off');
  return (
    <Setting label={t('Crossfade.title')} description={t('Crossfade.about')}>
      <div className="flex w-full items-center gap-3 sm:w-72">
        <Slider aria-label={t('Crossfade.title')} aria-valuetext={length} value={[crossfade]} min={0} max={CROSSFADE_MAX} step={1} onValueChange={([value]) => setCrossfade(value)} className="min-h-8" />
        <span className="w-24 shrink-0 text-right text-xs tabular-nums text-muted-foreground">{length}</span>
      </div>
    </Setting>
  );
}

export function PlaybackSettings() {
  const { t } = useTranslation();
  const canCrossfade = useCanCrossfade();
  const { progressShape, waveStyle, progressCursor } = useTheme();
  const { preferences, update } = usePreferences();
  return (
    <Card className="gap-0 divide-y py-0">
      <LoudnessSettings />
      <div className="p-4">
        <h3 className="mb-3 text-sm font-medium">{t('Appearance.progress')}</h3>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-5">
          {(['auto', ...progressShapes] as const).map((shape) => (
            <button
              key={shape}
              type="button"
              onClick={() => update({ playback: { progressShape: shape } })}
              aria-pressed={preferences.playback.progressShape === shape}
              className="grid min-h-20 place-items-center rounded-lg border p-2 text-sm text-muted-foreground hover:bg-muted aria-pressed:border-primary aria-pressed:bg-primary-soft aria-pressed:text-[var(--ink-accent)]"
            >
              {shape === 'auto' ? (
                t('Appearance.auto')
              ) : (
                <>
                  <ProgressShapePreview shape={shape} waveStyle={waveStyle} cursor={progressCursor} />
                  {t(`Appearance.progressShapes.${shape}`)}
                </>
              )}
            </button>
          ))}
        </div>
        <p className="mt-3 text-sm text-muted-foreground">{t(`Appearance.progressAbout.${progressShape}`)}</p>
      </div>
      {progressShape === 'wave' && <Choices label={t('Appearance.waveStyle')} options={waveStyles} value={waveStyle} onChange={(waveStyle) => update({ playback: { waveStyle } })} render={(style) => t(`Appearance.waveStyles.${style}`)} />}
      <Setting label={t('Appearance.progressCursor')} description={t(progressShape === 'plain' ? 'Appearance.progressCursorPlain' : 'Appearance.progressCursorAbout')}>
        <Switch aria-label={t('Appearance.progressCursor')} checked={progressShape !== 'plain' && progressCursor} disabled={progressShape === 'plain'} onCheckedChange={(progressCursor) => update({ playback: { progressCursor } })} />
      </Setting>
      {canCrossfade && <CrossfadeSetting />}
    </Card>
  );
}

export function LibrarySettings() {
  const { t } = useTranslation();
  const {
    preferences: { library },
    update,
  } = usePreferences();
  return (
    <Card className="gap-0 divide-y py-0">
      <Choices label={t('Appearance.defaultTab')} options={libraryTabs} value={library.defaultTab} onChange={(defaultTab) => update({ library: { defaultTab } })} render={(tab) => t(`LibraryPage.${tab === 'all' ? 'tabAll' : tab}`)} />
      <Choices label={t('Appearance.coverSize')} options={coverSizes} value={library.coverSize} onChange={(coverSize) => update({ library: { coverSize } })} render={(size) => t(`Appearance.${size}`)} />
      <Setting label={t('Appearance.metadata')} description={t('Appearance.metadataAbout')}>
        <Switch aria-label={t('Appearance.metadata')} checked={library.showMetadata} onCheckedChange={(showMetadata) => update({ library: { showMetadata } })} />
      </Setting>
    </Card>
  );
}

export function RegionSettings() {
  const { t } = useTranslation();
  const { preferences, update } = usePreferences();
  return (
    <Card className="gap-0 divide-y py-0">
      <Choices label={t('Appearance.language')} options={['browser', ...LANGUAGES] as const} value={preferences.regional.language} onChange={(language) => update({ regional: { language } })} render={(id) => t(`Appearance.languages.${id}`)} />
      <Choices label={t('Appearance.dateFormat')} options={dateFormats} value={preferences.regional.dateFormat} onChange={(dateFormat) => update({ regional: { dateFormat } })} render={(format) => (format === 'auto' ? t('Appearance.automatic') : { dmy: '31/12/2026', mdy: '12/31/2026', iso: '2026-12-31' }[format])} />
    </Card>
  );
}
