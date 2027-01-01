import { Link } from '@tanstack/react-router';
import { BarChart3, ChevronRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { DialogClose } from '@/components/ui/dialog';
import { formatListeningTime } from '@/lib/utils';
import type { StatsProps } from './response';

const rankingLabels = {
  artists: 'topArtists',
  genres: 'topGenres',
  albums: 'topAlbums',
  tracks: 'topTracks',
} as const;

export function ListeningSummary({ focus = 'overview', summary }: StatsProps) {
  const { t } = useTranslation();
  return (
    <section aria-label={t('StatsPage.description')} className="min-w-0 overflow-hidden rounded-xl border bg-card text-xs text-card-foreground shadow-sm">
      <h3 className="flex items-center gap-2 bg-gradient-to-br from-primary/10 to-transparent p-3 text-sm font-semibold">
        <BarChart3 aria-hidden className="size-4 shrink-0 text-primary" />
        {t('StatsPage.description')}
      </h3>
      <div className="space-y-3 p-3" aria-live="polite">
        {!summary.totalPlays ? (
          <p className="text-muted-foreground">{t('StatsPage.emptyDescription')}</p>
        ) : (
          <>
            {focus === 'overview' && <Metrics {...summary} />}
            {summary.rankings.map((ranking) => (
              <Ranking key={ranking.category} {...ranking} />
            ))}
          </>
        )}
      </div>
      <DialogClose asChild>
        <Link to="/stats" className="flex items-center justify-between gap-2 border-t p-3 font-medium text-primary hover:bg-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring">
          {t('AskMelody.openStats')}
          <ChevronRight aria-hidden className="size-4 shrink-0" />
        </Link>
      </DialogClose>
    </section>
  );
}

function Metrics({ totalSeconds, playsPerTrack, totalPlays, uniqueTracks }: StatsProps['summary']) {
  const { t, i18n } = useTranslation();
  const { hours, minutes } = formatListeningTime(totalSeconds);
  const time = hours > 0 ? `${hours}${t('StatsPage.hourShort')} ${minutes}${t('StatsPage.minuteShort')}` : `${minutes}${t('StatsPage.minuteShort')}`;
  return (
    <dl className="grid grid-cols-2 gap-3">
      <Metric label={t('StatsPage.totalPlays')} value={totalPlays.toLocaleString(i18n.language)} />
      <Metric label={t('StatsPage.listeningTime')} value={time} />
      <Metric label={t('StatsPage.uniqueTracks')} value={uniqueTracks.toLocaleString(i18n.language)} />
      <Metric label={t('AskMelody.playsPerTrack')} value={playsPerTrack.toLocaleString(i18n.language, { maximumFractionDigits: 1 })} />
    </dl>
  );
}

function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div className="[overflow-wrap:anywhere]">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-sm font-semibold tabular-nums">{value}</dd>
    </div>
  );
}

function Ranking({ category, entries }: StatsProps['summary']['rankings'][number]) {
  const { t, i18n } = useTranslation();
  const label = t(`StatsPage.${rankingLabels[category]}`);
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <h4 className="font-semibold">{label}</h4>
        <span aria-hidden className="text-muted-foreground">
          {t('StatsPage.plays')}
        </span>
      </div>
      {entries.length ? (
        <ol aria-label={label}>
          {entries.map(({ id, name, detail, count }, index) => (
            <li key={id} className="flex items-center gap-2 py-1">
              <span aria-hidden className="w-4 shrink-0 text-center tabular-nums text-muted-foreground">
                {index + 1}
              </span>
              <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                <p className="font-medium">{name}</p>
                {detail && <p className="text-muted-foreground">{detail}</p>}
              </div>
              <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 tabular-nums">
                <span className="sr-only">{t('StatsPage.plays')}: </span>
                {count.toLocaleString(i18n.language)}
              </span>
            </li>
          ))}
        </ol>
      ) : (
        <p className="text-muted-foreground">{t('AskMelody.noRanking')}</p>
      )}
    </div>
  );
}
