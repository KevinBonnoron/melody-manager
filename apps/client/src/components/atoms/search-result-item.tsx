import type { LucideIcon } from 'lucide-react';
import { Check, Disc, ExternalLink, Library, Loader2, Music, Plus, User } from 'lucide-react';
import { type ReactNode, useId, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ProviderChip } from '@/components/atoms/provider-chip';
import { supportsTrackPreview } from '@/components/search/track-preview';
import { TrackPreviewButton, TrackPreviewPanel } from '@/components/search/track-preview-panel';
import { Button } from '@/components/ui/button';
import { CommandItem } from '@/components/ui/command';
import { useTrackPreview } from '@/hooks/use-track-previews';
import { formatDuration } from '@/lib/utils';
import type { AlbumSearchResult, ArtistSearchResult, PlaylistSearchResult, TrackSearchResult } from '@/shared';

export interface LibraryStatus {
  isInLibrary: boolean;
  tracksInLibrary?: number;
  totalTracks?: number;
}

interface SearchResultItemProps {
  origin: string;
  provider: string;
  image: string;
  Icon: LucideIcon;
  title: string;
  subtitle: ReactNode;
  preview?: ReactNode;
  status: LibraryStatus;
  showProvider: boolean;
  isAdding: boolean;
  onAdd?: () => void;
}

function SearchResultItem({ origin, provider, image, Icon, title, subtitle, preview, status, showProvider, isAdding, onAdd }: SearchResultItemProps) {
  const { t } = useTranslation();
  const isComplete = status.isInLibrary && !status.tracksInLibrary;
  const isPartial = status.tracksInLibrary && status.totalTracks && status.tracksInLibrary < status.totalTracks;
  return (
    <CommandItem value={origin} keywords={[title]} className="flex items-center gap-2 p-2 sm:gap-3 sm:p-3 transition-colors hover:bg-secondary/60 focus-visible:ring-2 focus-visible:ring-primary/50 data-[selected=true]:bg-secondary/60">
      <div className="flex-shrink-0">
        {image ? (
          <img src={image} alt={title} className="h-12 w-12 rounded object-cover" />
        ) : (
          <div className="flex h-12 w-12 items-center justify-center rounded bg-muted">
            <Icon className="h-6 w-6 text-muted-foreground" />
          </div>
        )}
      </div>

      <div className="flex-1 min-w-0">
        <p className="font-semibold text-card-foreground truncate">{title}</p>
        {subtitle}
      </div>

      <div className="flex shrink-0 items-center gap-1">
        {showProvider && <ProviderChip provider={provider} iconOnly className="mr-1 size-5 rounded-md [&>svg]:size-3! [&>svg]:text-white!" />}
        {preview}
        <Button
          size="sm"
          variant="ghost"
          aria-label={t('GlobalSearch.openExternal')}
          title={t('GlobalSearch.openExternal')}
          onClick={(e) => {
            e.stopPropagation();
            window.open(origin, '_blank', 'noopener,noreferrer');
          }}
          className="transition-colors size-8 p-0 cursor-pointer"
        >
          <ExternalLink className="h-4 w-4" />
        </Button>
        {onAdd ? (
          <Button
            size="sm"
            aria-label={t('GlobalSearch.addToLibrary')}
            title={t('GlobalSearch.addToLibrary')}
            onClick={(e) => {
              e.stopPropagation();
              onAdd();
            }}
            disabled={isAdding || !!isComplete}
            variant="default"
            className="transition-all size-8 p-0 cursor-pointer"
          >
            {isAdding ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : isComplete ? (
              <Check className="h-4 w-4" />
            ) : isPartial ? (
              <span className="text-xs font-medium">
                {status.tracksInLibrary}/{status.totalTracks}
              </span>
            ) : (
              <Plus className="h-4 w-4 text-primary-foreground" />
            )}
          </Button>
        ) : (
          showProvider && <span className="size-8" aria-hidden="true" />
        )}
      </div>
    </CommandItem>
  );
}

function Subtitle({ left, right }: { left: string; right?: string }) {
  return (
    <div className="flex items-center gap-2 min-w-0">
      <p className="text-sm text-muted-foreground truncate">{left}</p>
      {right && <p className="flex-shrink-0 text-sm text-muted-foreground">{right}</p>}
    </div>
  );
}

interface ResultItemProps<T> {
  result: T;
  status: LibraryStatus;
  showProvider: boolean;
  isAdding: boolean;
  onAdd?: () => void;
}

function InlineTrackPreview({ id, result }: { id: string; result: TrackSearchResult }) {
  const { t } = useTranslation();
  const { state, retry } = useTrackPreview(result.origin);
  const panel = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (state && state.status !== 'loading') {
      panel.current?.scrollIntoView({ block: 'start' });
    }
  }, [state]);
  return (
    <div ref={panel} aria-live="polite" className="scroll-mt-20">
      <TrackPreviewPanel id={id} label={t('SearchPage.previewRegion', { title: result.title })} state={state} onRetry={retry} className="mx-2 mb-2" />
    </div>
  );
}

export function TrackResultItem({ result, status, showProvider, isAdding, onAdd }: ResultItemProps<TrackSearchResult>) {
  const id = useId();
  const [expanded, setExpanded] = useState(false);
  const canPreview = supportsTrackPreview(result.provider);
  return (
    <>
      <SearchResultItem
        preview={canPreview ? <TrackPreviewButton title={result.title} expanded={expanded} controls={id} onToggle={() => setExpanded(!expanded)} /> : showProvider && <span className="size-8" aria-hidden="true" />}
        origin={result.origin}
        provider={result.provider}
        image={result.coverUrl ?? ''}
        Icon={Music}
        title={result.title}
        subtitle={<Subtitle left={[result.artist, result.album].filter(Boolean).join(' • ')} right={result.duration ? formatDuration(result.duration) : undefined} />}
        status={status}
        showProvider={showProvider}
        isAdding={isAdding}
        onAdd={onAdd}
      />
      {canPreview && expanded && <InlineTrackPreview id={id} result={result} />}
    </>
  );
}

export function AlbumResultItem({ result, status, showProvider, isAdding, onAdd }: ResultItemProps<AlbumSearchResult>) {
  const { t } = useTranslation();
  const right = [result.trackCount ? t('GlobalSearch.tracksCount', { count: result.trackCount }) : null, result.releaseYear].filter(Boolean).join(' • ') || undefined;
  return <SearchResultItem origin={result.origin} provider={result.provider} image={result.coverUrl ?? ''} Icon={Disc} title={result.name} subtitle={<Subtitle left={result.artist ?? ''} right={right} />} status={status} showProvider={showProvider} isAdding={isAdding} onAdd={onAdd} />;
}

export function ArtistResultItem({ result, status, showProvider, isAdding, onAdd }: ResultItemProps<ArtistSearchResult>) {
  const { t } = useTranslation();
  const right = [result.albumCount ? t('GlobalSearch.albumsCount', { count: result.albumCount }) : null, result.trackCount ? t('GlobalSearch.tracksCount', { count: result.trackCount }) : null].filter(Boolean).join(' • ') || undefined;
  return <SearchResultItem origin={result.origin} provider={result.provider} image={result.coverUrl ?? ''} Icon={User} title={result.name} subtitle={<Subtitle left={result.genres?.join(', ') ?? ''} right={right} />} status={status} showProvider={showProvider} isAdding={isAdding} onAdd={onAdd} />;
}

export function PlaylistResultItem({ result, status, showProvider, isAdding, onAdd }: ResultItemProps<PlaylistSearchResult>) {
  const { t } = useTranslation();
  return (
    <SearchResultItem
      origin={result.origin}
      provider={result.provider}
      image={result.coverUrl ?? ''}
      Icon={Library}
      title={result.name}
      subtitle={<Subtitle left={result.owner ?? result.description ?? ''} right={result.trackCount ? t('GlobalSearch.tracksCount', { count: result.trackCount }) : undefined} />}
      status={status}
      showProvider={showProvider}
      isAdding={isAdding}
      onAdd={onAdd}
    />
  );
}
