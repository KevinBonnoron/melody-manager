import { ChevronDown, ListMusic } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { artistNames, useAlbumsById, useArtistsById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { getSourceColor } from '@/lib/source-colors';
import { DeviceSelector } from './device-selector';
import { PlaybackControls, TrackLike } from './playback-controlts';
import { PlayerArtwork } from './player-artwork';
import { ProgressBar } from './progress-bar';
import { QueueSheet } from './queue-sheet';

interface Props {
  open: boolean;
  onClose: () => void;
}

export function NowPlaying({ open, onClose }: Props) {
  const { t } = useTranslation();
  const { seek, activeDevice, playhead } = useMusicPlayer();
  const { track, isRemote } = useNowPlaying();
  const albumsById = useAlbumsById();
  const artistsById = useArtistsById();
  const [queueOpen, setQueueOpen] = useState(false);

  useEffect(() => {
    if (!open) {
      return;
    }

    const root = document.documentElement;
    const previousOverflow = root.style.overflow;
    root.style.overflow = 'hidden';

    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) {
        onClose();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('keydown', onKey);
      root.style.overflow = previousOverflow;
    };
  }, [open, onClose]);

  if (!open || !track) {
    return null;
  }

  const album = albumsById.get(track.album);
  const coverUrl = album ? getAlbumCoverUrl(album) : undefined;
  const sourceColor = getSourceColor(track.source);

  return (
    <div className="now-playing fixed inset-0 z-[150] flex flex-col overflow-x-hidden overflow-y-auto bg-background" role="dialog" aria-modal="true" aria-label={t('NowPlaying.title')}>
      <div className="now-light absolute inset-0 -z-10" style={{ background: `radial-gradient(ellipse at 50% 0%, ${sourceColor}33 0%, transparent 60%)` }} />

      <header className="flex shrink-0 items-center justify-between gap-3 px-4 py-3">
        <button type="button" onClick={onClose} className="grid h-9 w-9 place-items-center rounded-full text-muted-foreground hover:bg-muted/50 hover:text-foreground" aria-label={t('NowPlaying.close')}>
          <ChevronDown className="h-5 w-5" />
        </button>
        <div className="min-w-0 text-center">
          <div className="truncate text-[10px] font-semibold uppercase tracking-[0.12em] text-muted-foreground">{isRemote && activeDevice ? t('RemotePlayback.playingOn', { device: activeDevice.name }) : t('NowPlaying.title')}</div>
          {album && <div className="now-album truncate text-[12px] text-muted-foreground">{album.name}</div>}
        </div>
        <div className="h-9 w-9" />
      </header>

      <div className="now-stage">
        <div className="now-artboard flex items-center justify-center">
          <PlayerArtwork coverUrl={coverUrl} title={track.title} />
        </div>

        <div className="now-panel">
          <div className="now-console">
            <div className="now-caption flex items-start gap-3">
              <div className="min-w-0 flex-1">
                <h1 className="player-title truncate text-xl font-bold tracking-tight">{track.title}</h1>
                <p className="mt-1 truncate text-sm text-muted-foreground">{artistNames(track.artists, artistsById)}</p>
              </div>
              <TrackLike id={track.id} />
            </div>

            <span className="now-source inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[10.5px] font-semibold uppercase leading-none tracking-[0.08em]" style={{ background: `${sourceColor}22` }}>
              <span className="h-1.5 w-1.5 rounded-full" style={{ background: sourceColor }} />
              {track.source}
            </span>

            <ProgressBar trackId={track.id} playhead={playhead} onSeek={seek} chapters={track.metadata?.chapters} />
            <PlaybackControls variant="expanded" />

            <div className="now-extras flex items-center justify-center gap-2 border-t border-border/60 pt-3">
              <DeviceSelector />
              <button type="button" onClick={() => setQueueOpen(true)} className="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-[12px] text-muted-foreground hover:bg-muted/50 hover:text-foreground">
                <ListMusic className="h-4 w-4" />
                {t('NowPlaying.queue')}
              </button>
            </div>
          </div>
        </div>
      </div>

      <QueueSheet open={queueOpen} onOpenChange={setQueueOpen} elevated />
    </div>
  );
}
