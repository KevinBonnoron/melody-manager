import { ListMusic, Maximize2, PictureInPicture2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Slider } from '@/components/ui/slider';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useDocumentPip } from '@/hooks/use-document-pip';
import { useAlbumsById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { useVolumeControl } from '@/hooks/use-volume-control';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { useTheme } from '@/providers/ThemeProvider';
import { ControlDot } from './music-player/control-dot';
import { DeviceSelector } from './music-player/device-selector';
import { FormatSelector } from './music-player/format-selector';
import { MuteButton } from './music-player/mute-button';
import { PipPlayer } from './music-player/pip-player';
import { PlaybackControls } from './music-player/playback-controlts';
import { ProgressBar } from './music-player/progress-bar';
import { QueueSheet } from './music-player/queue-sheet';
import { TrackInfo } from './music-player/track-info';
import './music-player/player.css';

export function MusicPlayer({ onExpand }: { onExpand: () => void }) {
  const { t } = useTranslation();
  const { seek, activeDevice, playhead, audioFormat, setAudioFormat, queue } = useMusicPlayer();
  const { track, isRemote } = useNowPlaying();
  const { skin } = useTheme();
  const album = useAlbumsById().get(track?.album ?? '');
  const coverUrl = album ? getAlbumCoverUrl(album) : undefined;
  const artwork = skin === 'prism' ? coverUrl : undefined;
  const pip = useDocumentPip();
  const closePip = pip.close;
  const pipRoot = pip.pipWindow?.document.documentElement;
  const { level, isMuted, apply: applyVolume, toggle: handleVolumeToggle } = useVolumeControl();
  const [queueOpen, setQueueOpen] = useState(false);

  const holder = isRemote ? activeDevice : null;
  const nothingToShow = !track && !holder;

  useEffect(() => {
    if (!artwork) {
      return;
    }

    const root = document.documentElement;
    const image = `url(${JSON.stringify(artwork)})`;
    root.style.setProperty('--playing-art', image);
    pipRoot?.style.setProperty('--playing-art', image);
    return () => {
      root.style.removeProperty('--playing-art');
      pipRoot?.style.removeProperty('--playing-art');
    };
  }, [artwork, pipRoot]);

  useEffect(() => {
    if (nothingToShow) {
      closePip();
    }
  }, [nothingToShow, closePip]);

  if (nothingToShow) {
    return null;
  }

  return (
    <div className="music-dock fixed z-40 hidden overflow-hidden md:block left-[calc(3rem+var(--dock-inset))] peer-data-[state=expanded]:left-[calc(16rem+var(--dock-inset))] motion-safe:transition-[left] duration-200 ease-linear">
      {pip.pipWindow ? (
        <button type="button" onClick={closePip} className="flex w-full items-center gap-2.5 px-3.5 py-3 text-left transition-colors hover:bg-muted/40" title={t('MusicPlayer.closePip')}>
          <PictureInPicture2 className="h-4 w-4 shrink-0 text-primary" />
          <span className="min-w-0 flex-1 truncate text-sm text-muted-foreground">{t('MusicPlayer.playingInWindow')}</span>
          <span className="shrink-0 text-xs font-medium text-primary">{t('MusicPlayer.closePip')}</span>
        </button>
      ) : (
        <div className="player-deck">
          <ProgressBar chapters={track?.metadata?.chapters} trackId={track?.id} playhead={playhead} onSeek={seek} />
          <TrackInfo track={track} coverUrl={coverUrl} fallbackTitle={holder?.name} />
          <PlaybackControls variant="dock" />
          <div className="player-tools flex items-center justify-end">
            <DeviceSelector />
            <FormatSelector audioFormat={audioFormat} onFormatChange={setAudioFormat} />
            {pip.supported && (
              <Button variant="ghost" size="icon" onClick={pip.open} title={t('MusicPlayer.openPip')} aria-label={t('MusicPlayer.openPip')}>
                <PictureInPicture2 className="h-4 w-4" />
              </Button>
            )}
            <Button variant="ghost" size="icon" className="group relative" data-state={queueOpen ? 'open' : 'closed'} onClick={() => setQueueOpen(true)} title={t('NowPlaying.queue')} aria-label={t('NowPlaying.queue')}>
              <ListMusic className="h-4 w-4" />
              <ControlDot />
              {queue.length > 0 && <span className="absolute -top-0.5 -right-1 h-4 min-w-4 px-1 rounded-full bg-muted text-[9px] font-medium tabular-nums flex items-center justify-center text-muted-foreground">{queue.length > 99 ? '99+' : queue.length}</span>}
            </Button>
            <div className="player-volume flex items-center gap-1">
              <MuteButton onClick={handleVolumeToggle} isMuted={isMuted} volume={level} />
              <Slider aria-label={t('MusicPlayer.volume')} value={[level * 100]} max={100} step={1} onValueChange={([value]) => applyVolume(value / 100)} />
            </div>
            {track && (
              <Button variant="ghost" size="icon" onClick={onExpand} title={t('NowPlaying.title')} aria-label={t('NowPlaying.title')}>
                <Maximize2 className="h-4 w-4" />
              </Button>
            )}
          </div>
        </div>
      )}

      <QueueSheet open={queueOpen} onOpenChange={setQueueOpen} />
      {pip.pipWindow && createPortal(<PipPlayer coverUrl={coverUrl} />, pip.pipWindow.document.body)}
    </div>
  );
}
