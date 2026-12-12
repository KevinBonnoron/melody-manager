import { Link } from '@tanstack/react-router';
import { ListMusic, Loader2, Pause, Play, Sparkles, Volume2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent } from '@/components/ui/card';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { resolveAll, useTracksById } from '@/hooks/use-library-index';
import { usePlayerState } from '@/hooks/use-player-state';
import { getPlaylistCoverUrl } from '@/lib/cover-url';
import { startedFrom } from '@/lib/play-order';
import { cn } from '@/lib/utils';
import type { Playlist } from '@/shared';

interface Props {
  playlist: Playlist;
}

function usePlaylistName(playlist: Playlist) {
  const { t } = useTranslation();

  if (playlist.type === 'smart') {
    return t(`SmartPlaylist.${playlist.name}`, playlist.name);
  }

  return playlist.name;
}

export function PlaylistCard({ playlist }: Props) {
  const { t } = useTranslation();
  const coverUrl = getPlaylistCoverUrl(playlist);
  const trackCount = playlist.tracks.length;
  const displayName = usePlaylistName(playlist);
  const tracks = resolveAll(playlist.tracks, useTracksById());
  const playable = tracks.filter((track) => track.availability !== 'none');
  const { list } = usePlayerState();
  const { play, isPlaying, isLoading, togglePlayPause } = useMusicPlayer();
  const isCurrentPlaylist = startedFrom(list, tracks);
  const loading = isCurrentPlaylist && isLoading;
  const playing = isCurrentPlaylist && isPlaying;
  const playbackLabel = loading ? t('MusicPlayer.loadingPlayback') : isCurrentPlaylist ? (playing ? t('PlaylistPage.pause') : t('PlaylistPage.resume')) : t('PlaylistPage.play');

  return (
    <Link to="/playlists/$playlistId" params={{ playlistId: playlist.id }}>
      <Card className={cn('group transition-all hover:shadow-lg hover:shadow-primary/10 cursor-pointer overflow-hidden p-0 gap-0 relative', isCurrentPlaylist && 'playing-ring')}>
        <div className="relative h-[140px] md:h-[180px] overflow-hidden bg-gradient-to-br from-primary/20 to-accent/20 flex items-center justify-center">
          {coverUrl ? <img src={coverUrl} alt={displayName} className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105" /> : <ListMusic className="h-1/3 w-1/3 text-primary/60" />}
          {playlist.type === 'smart' && (
            <div className="absolute top-2 right-2">
              <Badge variant="secondary" className="text-xs font-medium shadow-lg backdrop-blur-sm bg-violet-500/90 text-white border-violet-400/50">
                <Sparkles className="h-3 w-3 mr-1" />
                {t('PlaylistCard.smartBadge')}
              </Badge>
            </div>
          )}

          <div className="absolute inset-x-0 bottom-0 h-2/3 bg-gradient-to-t from-black/80 via-black/40 to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-300" />

          {playable.length > 0 && (
            <button
              type="button"
              aria-label={playbackLabel}
              title={playbackLabel}
              aria-pressed={playing}
              aria-busy={loading || undefined}
              disabled={loading}
              className="absolute bottom-2 right-2 grid h-9 w-9 place-items-center rounded-full bg-primary text-primary-foreground shadow-lg transition-all duration-200 hover:scale-105 md:pointer-events-none md:translate-y-1 md:opacity-0 md:focus-visible:pointer-events-auto md:focus-visible:translate-y-0 md:focus-visible:opacity-100 md:group-hover:pointer-events-auto md:group-hover:translate-y-0 md:group-hover:opacity-100"
              onClick={(event) => {
                event.preventDefault();
                event.stopPropagation();
                if (isCurrentPlaylist) {
                  togglePlayPause();
                } else {
                  play(playable);
                }
              }}
            >
              {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : playing ? <Pause className="h-4 w-4" fill="currentColor" /> : <Play className="h-4 w-4" fill="currentColor" />}
            </button>
          )}

          {isCurrentPlaylist && (
            <div className="absolute top-2 left-2 bg-primary rounded-full p-1.5 shadow-md">
              <Volume2 className="h-3.5 w-3.5 text-primary-foreground" />
            </div>
          )}
        </div>
        <CardContent className="px-2 py-1.5">
          <div className="flex flex-col gap-0.5">
            <h3 className="font-semibold text-[11px] sm:text-xs line-clamp-1">{displayName}</h3>
            <p className="text-[11px] text-muted-foreground line-clamp-1">
              {trackCount} {t('PlaylistPage.tracks', { count: trackCount })}
            </p>
          </div>
        </CardContent>
      </Card>
    </Link>
  );
}
