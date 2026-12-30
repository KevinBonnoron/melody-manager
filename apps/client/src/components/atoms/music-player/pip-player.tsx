import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Slider } from '@/components/ui/slider';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { artistNames, useArtistsById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { useVolumeControl } from '@/hooks/use-volume-control';
import { formatDuration } from '@/lib/utils';
import { MuteButton } from './mute-button';
import { PlaybackControls } from './playback-controlts';
import { PlayerArtwork } from './player-artwork';

export function PipPlayer({ coverUrl }: { coverUrl?: string }) {
  const { t } = useTranslation();
  const { seek, currentTime, activeDevice } = useMusicPlayer();
  const { track, isRemote } = useNowPlaying();
  const duration = track?.duration ?? 0;
  const artists = artistNames(track?.artists, useArtistsById());
  const volume = useVolumeControl();
  const hostRef = useRef<HTMLDivElement>(null);
  const [scrub, setScrub] = useState<number | null>(null);

  // The window's own title, which the browser writes into a header the page
  // cannot style or remove. Naming the track there is the only use anyone can
  // make of that strip.
  useEffect(() => {
    const doc = hostRef.current?.ownerDocument;
    if (!doc) {
      return;
    }

    doc.title = track ? [track.title, artists].filter(Boolean).join(' — ') : t('NowPlaying.title');
  }, [track, artists, t]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: what changes is what invalidates the scrub, and none of it is read here
  useEffect(() => {
    setScrub(null);
  }, [track?.id, isRemote, activeDevice?.id]);
  const seekMax = Math.max(duration, 1);
  const position = Math.min(Math.max(scrub ?? currentTime, 0), seekMax);
  const progress = duration > 0 ? (position / duration) * 100 : 0;

  const commitScrub = () => {
    if (scrub !== null) {
      seek(position);
      setScrub(null);
    }
  };

  return (
    <div ref={hostRef} className="pip-player relative isolate flex min-h-screen w-full flex-col justify-center gap-1.5 overflow-hidden bg-background px-3 py-2 text-foreground">
      <div className="pip-row flex min-w-0 items-center gap-2.5">
        <PlayerArtwork coverUrl={coverUrl} title={track?.title ?? ''} />
        <div className="min-w-0 flex-1">
          <p className="player-title truncate text-sm font-semibold leading-tight">{track?.title ?? t('NowPlaying.title')}</p>
          <p className="truncate text-xs leading-tight text-muted-foreground">{artists}</p>
        </div>
        <PlaybackControls variant="pip" />
        <div className="player-volume flex shrink-0 items-center gap-1">
          <MuteButton onClick={volume.toggle} isMuted={volume.isMuted} volume={volume.level} />
          <Slider aria-label={t('MusicPlayer.volume')} value={[volume.level * 100]} max={100} step={1} onValueChange={([value]) => volume.apply(value / 100)} className="w-16" />
        </div>
      </div>

      <div className="player-seek flex items-center gap-2 text-[10px] tabular-nums text-muted-foreground">
        <span>{formatDuration(position)}</span>
        <input
          type="range"
          min={0}
          max={seekMax}
          step={1}
          value={position}
          disabled={duration <= 0}
          onChange={(event) => setScrub(event.target.valueAsNumber)}
          onPointerUp={commitScrub}
          onKeyUp={commitScrub}
          onBlur={commitScrub}
          aria-label={t('MusicPlayer.seek')}
          aria-valuetext={`${formatDuration(position)} / ${formatDuration(duration)}`}
          style={{ background: `linear-gradient(to right, var(--primary) ${progress}%, var(--muted) ${progress}%)` }}
          className="h-1.5 flex-1 cursor-pointer appearance-none rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring/50 [&::-webkit-slider-thumb]:h-3 [&::-webkit-slider-thumb]:w-3 [&::-webkit-slider-thumb]:appearance-none [&::-webkit-slider-thumb]:rounded-full [&::-webkit-slider-thumb]:bg-primary"
        />
        <span>{formatDuration(duration)}</span>
      </div>
    </div>
  );
}
