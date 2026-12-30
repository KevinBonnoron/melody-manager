import { useLiveQuery } from '@tanstack/react-db';
import { ChevronRight } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { trackPlayCollection } from '@/collections/track-play.collection';
import { AlbumCard } from '@/components/albums/album-card';
import { ArtistCard } from '@/components/artists/artist-card';
import { CardSkeletonGrid } from '@/components/atoms/card-skeleton';
import { type SelectionKind, SelectionScope } from '@/components/editor/selection';
import { EncoreBanner } from '@/components/encore/encore-banner';
import { PlaylistCard } from '@/components/playlists/playlist-card';
import { Button } from '@/components/ui/button';
import { useAlbums } from '@/hooks/use-album';
import { useArtists } from '@/hooks/use-artists';
import { useIsMobile } from '@/hooks/use-is-mobile';
import { useSmartPlaylists } from '@/hooks/use-playlists';
import type { Album, Artist, Playlist } from '@/shared';

const RECENT_LIMIT = 6;
function sortByCreatedDesc<T extends { created: string }>(items: T[]): T[] {
  return [...items].sort((a, b) => new Date(b.created).getTime() - new Date(a.created).getTime());
}

export function HomePage() {
  const { t } = useTranslation();
  const { data: allArtists = [], isLoading: isLoadingArtists } = useArtists();
  const { data: allAlbums = [], isLoading: isLoadingAlbums } = useAlbums();
  const { data: smartPlaylists = [], isLoading: isLoadingPlaylists } = useSmartPlaylists();
  const sortedArtists = useMemo(() => sortByCreatedDesc(allArtists), [allArtists]);
  const sortedAlbums = useMemo(() => sortByCreatedDesc(allAlbums), [allAlbums]);
  const sortedSmartPlaylists = useMemo(() => sortByCreatedDesc(smartPlaylists), [smartPlaylists]);
  const { data: plays = [] } = useLiveQuery({ query: (q) => q.from({ plays: trackPlayCollection }) });
  const today = new Date();
  const encoreYear = today.getMonth() === 11 ? today.getFullYear() : today.getMonth() === 0 ? today.getFullYear() - 1 : undefined;
  const showEncore = encoreYear !== undefined && plays.some((play) => new Date(play.created).getFullYear() === encoreYear);

  return (
    <div className="media-sections">
      {showEncore && <EncoreBanner year={encoreYear} />}
      <RecentSection<Playlist> title={t('HomePage.smartPlaylists')} items={sortedSmartPlaylists} isLoading={isLoadingPlaylists} gridClassName="media-grid" renderItem={(playlist) => <PlaylistCard key={playlist.id} playlist={playlist} />} />

      <RecentSection<Artist> title={t('HomePage.recentArtists')} items={sortedArtists} isLoading={isLoadingArtists} gridClassName="media-grid media-grid-artists media-carousel" skeletonVariant="circular" selectable="artist" renderItem={(artist) => <ArtistCard key={artist.id} artist={artist} />} />

      <RecentSection<Album> title={t('HomePage.recentAlbums')} items={sortedAlbums} isLoading={isLoadingAlbums} gridClassName="media-grid media-carousel" selectable="album" renderItem={(album) => <AlbumCard key={album.id} album={album} />} />
    </div>
  );
}

const MOBILE_LIMIT = 20;

interface RecentSectionProps<T> {
  title: string;
  items: T[];
  isLoading: boolean;
  renderItem: (item: T) => React.ReactNode;
  gridClassName: string;
  skeletonVariant?: 'default' | 'circular';
  selectable?: SelectionKind;
}

function RecentSection<T extends { id: string }>({ title, items, isLoading, renderItem, gridClassName, skeletonVariant, selectable }: RecentSectionProps<T>) {
  const { t } = useTranslation();
  const isMobile = useIsMobile();
  const [expanded, setExpanded] = useState(false);
  if (!isLoading && items.length === 0) {
    return null;
  }

  const hasMore = !isMobile && items.length > RECENT_LIMIT;
  const displayItems = isMobile ? items.slice(0, MOBILE_LIMIT) : expanded ? items : items.slice(0, RECENT_LIMIT);
  const grid = <div className={gridClassName}>{displayItems.map(renderItem)}</div>;
  return (
    <section>
      <div className="flex items-center justify-between mb-4">
        <h3 className="media-heading text-lg font-semibold">{title}</h3>
        {hasMore && (
          <Button variant="ghost" size="sm" onClick={() => setExpanded((prev) => !prev)} className="text-muted-foreground hover:text-foreground">
            {expanded ? t('LibraryPage.showLess') : t('LibraryPage.seeMore')}
            <ChevronRight className={`ml-1 h-4 w-4 transition-transform ${expanded ? 'rotate-90' : ''}`} />
          </Button>
        )}
      </div>
      {isLoading ? (
        <CardSkeletonGrid count={RECENT_LIMIT} gridClassName={gridClassName} variant={skeletonVariant} />
      ) : selectable ? (
        <SelectionScope kind={selectable} order={displayItems.map((item) => item.id)}>
          {grid}
        </SelectionScope>
      ) : (
        grid
      )}
    </section>
  );
}
