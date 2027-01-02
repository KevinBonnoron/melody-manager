import { Check, ListMusic, ListPlus, Loader2, Music2, Pause, Play } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { playlistsClient } from '@/clients/playlists.client';
import { albumCollection } from '@/collections/album.collection';
import { artistCollection } from '@/collections/artist.collection';
import { trackCollection } from '@/collections/track.collection';
import { Button } from '@/components/ui/button';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useAuthUser } from '@/hooks/use-auth-user';
import { artistNames, resolveAll, useLibraryIndex } from '@/hooks/use-library-index';
import { usePlayerState } from '@/hooks/use-player-state';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { fromTrack } from '@/lib/from-track';
import { startedFrom } from '@/lib/play-order';
import { cn, formatDuration } from '@/lib/utils';
import type { Track } from '@/shared';
import type { PlaylistProps } from './response';

export function Playlist(props: PlaylistProps) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { tracks: index, loading } = useLibraryIndex();
  const [unfiltered, setUnfiltered] = useState(false);
  const failed = trackCollection.status === 'error' || artistCollection.status === 'error' || albumCollection.status === 'error';
  const ready = !failed && !loading.tracks && !loading.artists && !loading.albums;
  const ids = unfiltered ? props.fallbackTrackIds : props.trackIds;
  const tracks = useMemo(() => (ready ? resolveAll(ids, index) : []), [ready, ids, index]);

  const { artists, album, genres, track, fromYear, toYear, liked, minutes } = props;
  const criteria =
    ready && !props.trackIds.length && !unfiltered
      ? [artists?.join(', '), album, genres?.join(', '), track, fromYear || toYear ? `${fromYear ?? '…'}–${toYear ?? '…'}` : undefined, liked !== undefined ? t(liked ? 'AskMelody.likedOnly' : 'AskMelody.unratedOnly') : undefined, minutes && t('AskMelody.minutes', { minutes })].filter(Boolean).join(' · ')
      : '';

  return (
    <section aria-label={props.title} className="min-w-0 overflow-hidden rounded-xl border bg-card text-card-foreground shadow-sm">
      <div className="flex items-center gap-3 bg-gradient-to-br from-primary/10 to-transparent p-3">
        <div className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">{!failed && !ready ? <Loader2 className="size-5 animate-spin" /> : <ListMusic className="size-5" />}</div>
        <div className="min-w-0">
          <h3 className="text-sm font-semibold leading-snug [overflow-wrap:anywhere]">{props.title}</h3>
          {tracks.length > 0 && <p className="text-xs text-muted-foreground">{t(!props.order || props.order === 'shuffle' ? 'AskMelody.localShuffle' : 'AskMelody.localSelection')}</p>}
          {failed ? (
            <p role="alert" className="text-xs text-destructive">
              {t('AskMelody.libraryError')}
            </p>
          ) : (
            <p aria-live="polite" className="text-xs text-muted-foreground">
              {!ready ? t('AskMelody.libraryLoading') : tracks.length ? `${tracks.length} ${t('PlaylistPage.tracks', { count: tracks.length })} · ${formatDuration(tracks.reduce((sum, track) => sum + track.duration, 0))}` : t(criteria ? 'AskMelody.noMatches' : 'AskMelody.noPlayable')}
            </p>
          )}
        </div>
      </div>
      {criteria && (
        <div className="space-y-2 px-3 pb-3">
          <p className="text-xs text-muted-foreground wrap-anywhere">{t('AskMelody.appliedFilters', { criteria })}</p>
          {props.fallbackTrackIds && (
            <Button size="sm" variant="outline" onClick={() => setUnfiltered(true)}>
              {t('AskMelody.removeFilters')}
            </Button>
          )}
        </div>
      )}
      {tracks.length > 0 && <Preview key={user.id} title={props.title} tracks={tracks} />}
    </section>
  );
}

function Preview({ title, tracks }: { title: string; tracks: Track[] }) {
  const { t } = useTranslation();
  const { albums, artists } = useLibraryIndex();
  const { play, currentTrack, isPlaying, isLoading, togglePlayPause } = useMusicPlayer();
  const { list } = usePlayerState();
  const active = startedFrom(list, tracks);
  const playing = active && isPlaying;
  const loading = active && isLoading;

  return (
    <>
      <ol className="max-h-48 overflow-y-auto px-1.5">
        {tracks.map((track) => {
          const album = albums.get(track.album);
          const cover = album && getAlbumCoverUrl(album);
          const current = currentTrack?.id === track.id;
          const pause = current && isPlaying;
          return (
            <li key={track.id}>
              <button
                type="button"
                aria-label={pause ? t('MusicPlayer.pause') : t('AskMelody.playTrack', { title: track.title })}
                disabled={current && isLoading}
                className="group flex w-full items-center gap-2.5 rounded-md p-1.5 text-left hover:bg-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                onClick={() => (current ? togglePlayPause() : play(fromTrack(track, tracks)))}
              >
                <span className="relative grid size-8 shrink-0 place-items-center overflow-hidden rounded bg-muted text-muted-foreground">
                  {cover ? <img src={cover} alt="" loading="lazy" className="size-full object-cover" /> : <Music2 className="size-4" />}
                  <span className={cn('absolute inset-0 grid place-items-center bg-black/60 text-white transition-opacity', !current && 'opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100')}>
                    {pause ? <Pause className="size-3" fill="currentColor" /> : <Play className="size-3" fill="currentColor" />}
                  </span>
                </span>
                <span className="min-w-0 flex-1">
                  <span className={cn('block truncate text-xs font-medium', current && 'text-primary')}>{track.title}</span>
                  <span className="block truncate text-xs text-muted-foreground">{artistNames(track.artists, artists) || album?.name}</span>
                </span>
                <span className="text-xs tabular-nums text-muted-foreground">{formatDuration(track.duration)}</span>
              </button>
            </li>
          );
        })}
      </ol>
      <div className="flex flex-wrap gap-2 border-t p-2.5">
        <Button size="sm" className="grow text-xs" disabled={loading} onClick={() => (active ? togglePlayPause() : play(tracks))}>
          {loading ? <Loader2 className="animate-spin" /> : playing ? <Pause fill="currentColor" /> : <Play fill="currentColor" />}
          {loading ? t('MusicPlayer.loadingPlayback') : playing ? t('PlaylistPage.pause') : active ? t('PlaylistPage.resume') : t('PlaylistPage.play')}
        </Button>
        <SavePlaylist key={title} title={title} tracks={tracks} />
      </div>
    </>
  );
}

function SavePlaylist({ title, tracks }: { title: string; tracks: Track[] }) {
  const { t } = useTranslation();
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [savedIds, setSavedIds] = useState<string[]>();
  const saved = savedIds?.length === tracks.length && tracks.every((track, i) => track.id === savedIds[i]);

  async function save() {
    setSaving(true);
    setFailed(false);
    const trackIds = tracks.map((track) => track.id);
    try {
      await playlistsClient.create({ name: title, trackIds });
      setSavedIds(trackIds);
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <Button size="sm" variant="outline" className="grow text-xs" onClick={save} disabled={saving || saved} aria-busy={saving}>
        {saving ? <Loader2 className="animate-spin" /> : saved ? <Check /> : <ListPlus />}
        {saved ? t('AskMelody.savedPlaylist') : t('AskMelody.savePlaylist')}
      </Button>
      {failed && (
        <p role="alert" className="w-full text-xs text-destructive">
          {t('AskMelody.saveError')}
        </p>
      )}
    </>
  );
}
