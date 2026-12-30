import { Link } from '@tanstack/react-router';
import { Music2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ProviderChip } from '@/components/atoms/provider-chip';
import { ArtistLinks } from '@/components/library/artist-links';
import { MediaCard } from '@/components/library/media-card';
import { resolveAll, useAlbumsById, useArtistsById, useGenresById } from '@/hooks/use-library-index';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { formatDuration } from '@/lib/utils';
import { useTheme } from '@/providers/ThemeProvider';
import type { Track } from '@/shared';

interface Props {
  track: Track;
  onPlay: (track: Track) => void;
  isPlaying?: boolean;
  isLoading?: boolean;
}

export function TrackCard({ track, onPlay, isPlaying = false, isLoading = false }: Props) {
  const { t } = useTranslation();
  const { skin, showMetadata } = useTheme();
  const album = useAlbumsById().get(track.album);
  const coverUrl = album && getAlbumCoverUrl(album);
  const artists = resolveAll(track.artists, useArtistsById());
  const genreIndex = useGenresById();
  const unavailable = track.availability === 'none';
  const label = isLoading ? t('MusicPlayer.loadingPlayback') : `${t(isPlaying ? 'MusicPlayer.pause' : 'MusicPlayer.play')} ${track.title}`;
  const genres = showMetadata ? resolveAll(track.genres, genreIndex) : undefined;
  return (
    <MediaCard
      kind="track"
      skin={skin}
      unavailable={unavailable ? t('Track.unavailable') : undefined}
      artwork={coverUrl ? <img src={coverUrl} alt="" /> : <Music2 />}
      badge={showMetadata && <ProviderChip provider={track.source} iconOnly />}
      playback={{ available: !unavailable, current: isPlaying || isLoading, playing: isPlaying, loading: isLoading, label, onToggle: () => onPlay(track) }}
      title={track.title}
      subtitle={
        <>
          <ArtistLinks artists={artists} />
          {album && (
            <>
              {artists.length > 0 && ' · '}
              <Link to="/albums/$albumId" params={{ albumId: album.id }} onClick={(event) => event.stopPropagation()}>
                {album.name}
              </Link>
            </>
          )}
        </>
      }
      details={
        genres && (
          <>
            <span>{formatDuration(track.duration)}</span>
            {genres.length > 0 && <span className="media-tag truncate">{genres[0].name}</span>}
            {genres.length > 1 && <span>+{genres.length - 1}</span>}
          </>
        )
      }
    />
  );
}
