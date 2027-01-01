import { CircleAlert, ListMusic, Loader2 } from 'lucide-react';
import type { KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import type { TrackPreviewState } from '@/hooks/use-track-previews';
import { cn, formatDuration } from '@/lib/utils';
import { type PreviewSegment, previewCauseKey, toPreviewSegments, totalDuration } from './track-preview';

interface Props {
  id: string;
  label: string;
  state?: TrackPreviewState;
  className?: string;
  onRetry: () => void;
}

function visibleTiming(segment: PreviewSegment) {
  if (segment.start === null || segment.end === null) {
    return formatDuration(segment.duration);
  }

  return `${formatDuration(segment.start)} – ${formatDuration(segment.end)}`;
}

type Translate = ReturnType<typeof useTranslation>['t'];

function spokenTiming(segment: PreviewSegment, t: Translate) {
  if (segment.start === null || segment.end === null) {
    return t('SearchPage.previewSegmentDuration', { duration: formatDuration(segment.duration, 'long') });
  }

  return t('SearchPage.previewSegmentRange', { start: formatDuration(segment.start, 'long'), end: formatDuration(segment.end, 'long') });
}

function stopPreviewEnter(event: KeyboardEvent<HTMLButtonElement>) {
  if (event.key === 'Enter') {
    event.stopPropagation();
  }
}

interface ToggleProps {
  title: string;
  expanded: boolean;
  controls: string;
  onToggle: () => void;
}

export function TrackPreviewButton({ title, expanded, controls, onToggle }: ToggleProps) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      aria-expanded={expanded}
      aria-controls={expanded ? controls : undefined}
      onKeyDown={stopPreviewEnter}
      onClick={(event) => {
        event.stopPropagation();
        onToggle();
      }}
      className={cn('grid size-8 shrink-0 place-items-center rounded-md text-muted-foreground outline-none transition-colors hover:bg-muted/50 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50', expanded && 'bg-muted/60 text-foreground')}
      title={t('SearchPage.previewTracks')}
      aria-label={t('SearchPage.previewTracksFor', { title })}
    >
      <ListMusic className="size-4 text-current" aria-hidden="true" />
    </button>
  );
}

export function TrackPreviewPanel({ id, label, state, className, onRetry }: Props) {
  const { t } = useTranslation();
  const causeKey = state?.status === 'error' ? previewCauseKey(state.cause) : undefined;
  const segments = state?.status === 'ready' ? toPreviewSegments(state.tracks) : [];
  const total = formatDuration(totalDuration(segments));
  const spokenTotal = t('SearchPage.previewSegmentDuration', { duration: formatDuration(totalDuration(segments), 'long') });

  return (
    <div id={id} className={cn('rounded-lg border border-border bg-muted/20 p-2.5', className)}>
      {(state === undefined || state.status === 'loading') && (
        <p className="flex items-center gap-2 text-[11.5px] text-muted-foreground">
          <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
          {t('SearchPage.previewLoading')}
        </p>
      )}

      {state?.status === 'error' && (
        <div className="flex items-start gap-2 text-[11.5px]">
          <CircleAlert className="mt-px h-3.5 w-3.5 shrink-0 text-destructive" aria-hidden="true" />
          <div className="min-w-0 flex-1">
            <p className="text-destructive">{t('SearchPage.previewFailed')}</p>
            {causeKey !== undefined && <p className="mt-0.5 text-[11px] text-muted-foreground">{t(causeKey)}</p>}
          </div>
          <Button type="button" size="xs" variant="ghost" className="shrink-0" onKeyDown={stopPreviewEnter} onClick={onRetry}>
            {t('SearchPage.previewRetry')}
          </Button>
        </div>
      )}

      {state?.status === 'ready' && segments.length === 0 && <p className="text-[11.5px] text-muted-foreground">{t('SearchPage.previewEmpty')}</p>}

      {segments.length > 0 && (
        <>
          <div className="mb-1.5 flex items-baseline justify-between gap-3 border-b border-border/60 pb-1.5">
            <p className="text-[10.5px] uppercase tracking-[0.1em] font-semibold text-muted-foreground">{t('SearchPage.previewCount', { count: segments.length })}</p>
            <p className="shrink-0 text-[11px] tabular-nums text-muted-foreground">
              <span aria-hidden="true">{total}</span>
              <span className="sr-only">{spokenTotal}</span>
            </p>
          </div>
          <ol aria-label={label} className="columns-[260px] gap-x-6">
            {segments.map((segment) => (
              <li key={segment.key} className="flex items-baseline gap-2 break-inside-avoid rounded px-1 py-[3px] text-[12px] hover:bg-muted/40">
                <span className="w-5 shrink-0 text-right tabular-nums text-[11px] text-muted-foreground" aria-hidden="true">
                  {segment.position}
                </span>
                <span className="min-w-0 flex-1 truncate">{segment.title}</span>
                <span className="shrink-0 tabular-nums text-[11px] text-muted-foreground" aria-hidden="true">
                  {visibleTiming(segment)}
                </span>
                <span className="sr-only">{spokenTiming(segment, t)}</span>
              </li>
            ))}
          </ol>
        </>
      )}
    </div>
  );
}
