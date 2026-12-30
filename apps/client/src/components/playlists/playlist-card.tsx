import { Link } from '@tanstack/react-router';
import { ListMusic, Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MediaCard } from '@/components/library/media-card';
import { useCardPlayback } from '@/components/library/use-card-playback';
import { resolveAll, useTracksById } from '@/hooks/use-library-index';
import { usePlayerState } from '@/hooks/use-player-state';
import { getPlaylistCoverUrl } from '@/lib/cover-url';
import { startedFrom } from '@/lib/play-order';
import { useTheme } from '@/providers/ThemeProvider';
import type { Playlist } from '@/shared';

interface Props {
  playlist: Playlist;
}

export function PlaylistCard({ playlist }: Props) {
  const { t } = useTranslation();
  const { skin, showMetadata } = useTheme();
  const coverUrl = getPlaylistCoverUrl(playlist);
  const trackCount = playlist.tracks.length;
  const smart = playlist.type === 'smart';
  const displayName = smart ? t(`SmartPlaylist.${playlist.name}`, playlist.name) : playlist.name;
  const tracks = resolveAll(playlist.tracks, useTracksById());
  const { list } = usePlayerState();
  const playback = useCardPlayback('playlist', startedFrom(list, tracks), tracks);

  return (
    <Link to="/playlists/$playlistId" params={{ playlistId: playlist.id }} className="block min-w-0">
      <MediaCard
        kind="playlist"
        skin={skin}
        artwork={coverUrl ? <img src={coverUrl} alt="" /> : <ListMusic />}
        title={displayName}
        badge={
          showMetadata &&
          smart && (
            <span className="media-smart" title={t('PlaylistCard.smartBadge')}>
              <Sparkles className="size-3.5 shrink-0" />
              <span>{t('PlaylistCard.smartBadge')}</span>
            </span>
          )
        }
        playback={playback}
        details={
          showMetadata && (
            <span className="truncate">
              {trackCount} {t('PlaylistPage.tracks', { count: trackCount })}
            </span>
          )
        }
      />
    </Link>
  );
}
