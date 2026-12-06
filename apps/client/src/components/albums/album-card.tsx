import { Link } from '@tanstack/react-router';
import { Download, Loader2, Music2, Pause, Play, Volume2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent } from '@/components/ui/card';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { resolveAll, useArtistsById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { useAlbumTracks } from '@/hooks/use-tracks';
import { getAlbumDownloadStatus } from '@/lib/album-download-status';
import { albumTypeLabelKey, distinctiveAlbumType } from '@/lib/album-type';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { cn, getProviderColor } from '@/lib/utils';
import type { Album } from '@/shared';
import { SelectBox, SelectRing } from '../editor/select-mark';
import { inSelectionMode, selection, useSelectionOrder } from '../editor/selection';
import { useLongPressSelect } from '../editor/use-long-press-select';

interface Props {
  album: Album;
}

export function AlbumCard({ album }: Props) {
  const { t } = useTranslation();
  const artists = resolveAll(album.artists, useArtistsById());
  const { data: tracks = [] } = useAlbumTracks(album.id);
  const trackCount = tracks.length;
  const providerType = tracks[0]?.source;
  const { track: nowPlaying } = useNowPlaying();
  const { play, isPlaying, isLoading, togglePlayPause } = useMusicPlayer();
  const isCurrentAlbum = nowPlaying?.album === album.id;
  const loading = isCurrentAlbum && isLoading;
  const playing = isCurrentAlbum && isPlaying;
  const playbackLabel = loading ? t('MusicPlayer.loadingPlayback') : isCurrentAlbum ? (playing ? t('AlbumPage.pauseAlbum') : t('AlbumPage.resumeAlbum')) : t('AlbumPage.playAlbum');
  const { status: downloadStatus } = getAlbumDownloadStatus(tracks);
  const unavailable = trackCount > 0 && tracks.every((track) => track.availability === 'none');
  const playable = tracks.filter((track) => track.availability !== 'none');
  const coverUrl = getAlbumCoverUrl(album);
  const kind = distinctiveAlbumType(album);
  const selectionOrder = useSelectionOrder();
  const { swallowClick, ...longPress } = useLongPressSelect('album', album.id);
  return (
    <Card
      className={cn('group transition-all overflow-hidden p-0 gap-0 relative pointer-coarse:select-none [-webkit-touch-callout:none]', unavailable ? 'opacity-45 saturate-0' : 'cursor-pointer hover:shadow-lg hover:shadow-primary/10', isCurrentAlbum && 'playing-ring')}
      title={unavailable ? t('Album.unavailable') : undefined}
      {...longPress}
      onClickCapture={(event) => {
        if (swallowClick(event)) {
          return;
        }
        if (inSelectionMode()) {
          event.preventDefault();
          event.stopPropagation();
          selection.pick('album', album.id, selectionOrder, event.shiftKey);
        }
      }}
    >
      <Link to="/albums/$albumId" params={{ albumId: album.id }} className="relative flex aspect-square items-center justify-center overflow-hidden bg-gradient-to-br from-primary/20 to-accent/20">
        {coverUrl ? <img src={coverUrl} alt={album.name} className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105" /> : <Music2 className="h-1/3 w-1/3 text-primary/60" />}

        {providerType && (
          <div className="absolute top-2 right-2">
            <Badge variant="secondary" className={`text-xs font-medium shadow-lg backdrop-blur-sm ${getProviderColor(providerType, 'contrast')}`}>
              {providerType}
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
            className="absolute bottom-2 right-2 grid h-9 w-9 place-items-center rounded-full bg-primary text-primary-foreground shadow-lg transition-all duration-200 hover:scale-105 md:pointer-events-none md:translate-y-1 md:opacity-0 md:focus-visible:pointer-events-auto md:focus-visible:translate-y-0 md:focus-visible:opacity-100 md:group-hover:pointer-events-auto md:group-hover:translate-y-0 md:group-hover:opacity-100 [[data-select-mode]_&]:hidden"
            onClick={(event) => {
              event.preventDefault();
              event.stopPropagation();
              if (isCurrentAlbum) {
                togglePlayPause();
              } else {
                play(playable);
              }
            }}
          >
            {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : playing ? <Pause className="h-4 w-4" fill="currentColor" /> : <Play className="h-4 w-4" fill="currentColor" />}
          </button>
        )}

        {isCurrentAlbum && (
          <div className="absolute top-2 left-2 bg-primary rounded-full p-1.5 shadow-md [[data-select-mode]_&]:hidden pointer-fine:[[data-can-select]_.group:hover_&]:hidden">
            <Volume2 className="h-3.5 w-3.5 text-primary-foreground" />
          </div>
        )}
      </Link>
      <SelectBox kind="album" id={album.id} label={t('Selection.select', { name: album.name })} className="absolute top-2 left-2 size-5" />
      <CardContent className="px-1.5 py-1 sm:px-2 sm:py-1.5">
        <div className="flex flex-col gap-0 sm:gap-0.5">
          <Link to="/albums/$albumId" params={{ albumId: album.id }} className="font-semibold text-[11px] sm:text-xs line-clamp-1 hover:underline">
            {album.name}
          </Link>
          <p className="hidden truncate text-[11px] text-muted-foreground sm:block">
            {artists.length
              ? artists.map((artist, index) => (
                  <span key={artist.id}>
                    {index > 0 && ', '}
                    <Link to="/artists/$artistId" params={{ artistId: artist.id }} className="transition-colors hover:text-foreground hover:underline">
                      {artist.name}
                    </Link>
                  </span>
                ))
              : t('AlbumPage.unknownArtist')}
          </p>
          <p className="hidden sm:flex text-[11px] text-muted-foreground items-center gap-1">
            <span>
              {trackCount} {t('AlbumPage.tracks', { count: trackCount })}
            </span>
            {kind && <span className="rounded-sm bg-muted px-1 uppercase tracking-wide">{t(albumTypeLabelKey(kind))}</span>}
            {downloadStatus !== 'none' && providerType === 'youtube' && <Download className="h-3 w-3 text-muted-foreground/70" />}
          </p>
        </div>
      </CardContent>
      <SelectRing kind="album" id={album.id} className="ring-inset" />
    </Card>
  );
}
