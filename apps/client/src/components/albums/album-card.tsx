import { Link } from '@tanstack/react-router';
import { Download, Music2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ProviderChip } from '@/components/atoms/provider-chip';
import { ArtistLinks } from '@/components/library/artist-links';
import { MediaCard } from '@/components/library/media-card';
import { SelectableCard } from '@/components/library/selectable-card';
import { useCardPlayback } from '@/components/library/use-card-playback';
import { resolveAll, useArtistsById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { useAlbumTracks } from '@/hooks/use-tracks';
import { getAlbumDownloadStatus } from '@/lib/album-download-status';
import { albumTypeLabelKey, distinctiveAlbumType } from '@/lib/album-type';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { useTheme } from '@/providers/ThemeProvider';
import type { Album } from '@/shared';

interface Props {
  album: Album;
}

export function AlbumCard({ album }: Props) {
  const { t } = useTranslation();
  const { skin, showMetadata } = useTheme();
  const artists = resolveAll(album.artists, useArtistsById());
  const { data: tracks = [] } = useAlbumTracks(album.id);
  const trackCount = tracks.length;
  const providerType = tracks[0]?.source;
  const { track: nowPlaying } = useNowPlaying();
  const playback = useCardPlayback('album', nowPlaying?.album === album.id, tracks);
  const coverUrl = getAlbumCoverUrl(album);
  const kind = distinctiveAlbumType(album);
  return (
    <SelectableCard kind="album" id={album.id} name={album.name}>
      <MediaCard
        kind="album"
        skin={skin}
        unavailable={trackCount > 0 && !playback.available ? t('Album.unavailable') : undefined}
        artwork={coverUrl ? <img src={coverUrl} alt={album.name} /> : <Music2 />}
        coverLink={(content) => (
          <Link to="/albums/$albumId" params={{ albumId: album.id }}>
            {content}
          </Link>
        )}
        badge={showMetadata && providerType && <ProviderChip provider={providerType} iconOnly />}
        playback={playback}
        title={
          <Link to="/albums/$albumId" params={{ albumId: album.id }}>
            {album.name}
          </Link>
        }
        subtitle={artists.length ? <ArtistLinks artists={artists} /> : t('AlbumPage.unknownArtist')}
        details={
          showMetadata && (
            <>
              <span className="truncate">
                {trackCount} {t('AlbumPage.tracks', { count: trackCount })}
                {album.year ? ` · ${album.year}` : ''}
              </span>
              {kind && <span className="media-tag">{t(albumTypeLabelKey(kind))}</span>}
              {providerType === 'youtube' && getAlbumDownloadStatus(tracks).status !== 'none' && <Download className="size-3 shrink-0 -translate-y-px" />}
            </>
          )
        }
      />
    </SelectableCard>
  );
}
