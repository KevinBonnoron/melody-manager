import { Check, FastForward, Heart, HeartOff, ListMusic, ListX, Loader2, type LucideIcon, Pause, Play, Repeat, Repeat1, Rewind, Shuffle, SkipBack, SkipForward, Timer, Volume2, VolumeX, X } from 'lucide-react';
import { createContext, useContext, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { DeviceSelector } from '@/components/atoms/music-player/device-selector';
import { FormatSelector } from '@/components/atoms/music-player/format-selector';
import { queueBounds } from '@/components/atoms/music-player/queue-bounds';
import { QueueSheet } from '@/components/atoms/music-player/queue-sheet';
import { Button } from '@/components/ui/button';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { artistNames, useLibraryIndex } from '@/hooks/use-library-index';
import { usePlayerState } from '@/hooks/use-player-state';
import { useTrackRatings } from '@/hooks/use-ratings';
import { serverNow } from '@/lib/server-clock';
import { formatDuration } from '@/lib/utils';
import type { RatingValue } from '@/shared';
import type { PlayerProps } from './response';

export const PlayerTarget = createContext('');

interface ProposalProps {
  label: string;
  icon: LucideIcon;
  active?: boolean;
  disabled?: boolean;
  reason?: string;
  apply: () => void | false | Promise<unknown>;
}

function Proposal({ label, icon: Icon, active, disabled, reason, apply }: ProposalProps) {
  const { t } = useTranslation();
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);

  async function accept() {
    setPending(true);
    setFailed(false);
    try {
      setFailed((await apply()) === false);
    } catch {
      setFailed(true);
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="space-y-1">
      <Button size="sm" variant={active ? 'outline' : 'default'} className="h-auto min-h-8 max-w-full py-1.5 text-left whitespace-normal wrap-anywhere" disabled={pending || active || disabled || !!reason} aria-busy={pending} onClick={accept}>
        {pending ? <Loader2 className="animate-spin" /> : active ? <Check /> : <Icon />}
        {label}
      </Button>
      {reason && <p className="text-xs text-muted-foreground">{reason}</p>}
      {failed && (
        <p role="alert" className="text-xs text-destructive">
          {t('AskMelody.playerError')}
        </p>
      )}
    </div>
  );
}

function RatingAction({ id, title, value }: { id: string; title: string; value: RatingValue | null }) {
  const { t } = useTranslation();
  const { ratingOf, rate, isReady, isError } = useTrackRatings();
  const active = isReady && (ratingOf(id)?.value ?? null) === value;
  const label = t(`AskMelody.${value ?? 'clearRating'}`, { title });
  return <Proposal label={label} icon={value === 'like' ? Heart : value === 'dislike' ? HeartOff : X} active={active} disabled={!isReady} reason={isError ? t('AskMelody.libraryError') : undefined} apply={() => rate(id, value)?.when('settled')} />;
}

function OpenQueue() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        <ListMusic />
        {t('QueueSheet.title')}
      </Button>
      {open && <QueueSheet open onOpenChange={setOpen} elevated />}
    </>
  );
}

export function PlayerAction(props: PlayerProps) {
  return props.action === 'next' || props.action === 'previous' ? <Navigation action={props.action} /> : <PlayerControl {...props} />;
}

function Navigation({ action }: { action: 'next' | 'previous' }) {
  const { t } = useTranslation();
  const state = usePlayerState();
  const { playNext, playPrevious } = useMusicPlayer();
  const { tracks, artists } = useLibraryIndex();
  const next = action === 'next';
  const id = queueBounds(state)[action];
  const destination = id && id !== state.track ? tracks.get(id) : undefined;
  const label = t(`NowPlaying.${action}`);
  const reason = !state.track ? t('QueueSheet.emptyTitle') : !id ? t(next ? 'AskMelody.lastTrack' : 'AskMelody.firstTrack') : undefined;
  return <Proposal label={destination ? [label, destination.title, artistNames(destination.artists, artists)].filter(Boolean).join(' · ') : label} icon={next ? SkipForward : SkipBack} reason={reason} apply={next ? playNext : playPrevious} />;
}

function PlayerControl(props: PlayerProps) {
  const { t } = useTranslation();
  const id = useContext(PlayerTarget);
  const { tracks, artists } = useLibraryIndex();
  const player = useMusicPlayer();
  const { action } = props;
  switch (action) {
    case 'queue':
      return <OpenQueue />;
    case 'devices':
      return <DeviceSelector showLabel />;
    case 'audioFormat':
      return <FormatSelector showLabel audioFormat={player.audioFormat} onFormatChange={player.setAudioFormat} />;
  }

  const { playhead, queue, repeatMode, volumeControl } = player;
  function control(label: string, icon: LucideIcon, apply: ProposalProps['apply'], active = false, reason?: string) {
    return <Proposal label={label} icon={icon} reason={reason} active={active} apply={apply} />;
  }

  switch (action) {
    case 'repeatAll':
    case 'repeatOff': {
      const mode = action === 'repeatAll' ? 'all' : 'none';
      return control(t(action === 'repeatOff' ? 'AskMelody.repeatOff' : 'MusicPlayer.repeatAll'), Repeat, () => player.setRepeat(mode), repeatMode === mode);
    }
    case 'shuffleOn':
    case 'shuffleOff': {
      const shuffle = action === 'shuffleOn';
      return control(t(`MusicPlayer.${action}`), Shuffle, () => player.setShuffle(shuffle), player.shuffle === shuffle);
    }
    case 'clearQueue':
      return control(t('AskMelody.clearQueue', { count: queue.length }), ListX, player.clearQueue, false, !queue.length ? t('QueueSheet.emptyTitle') : undefined);
    case 'volume':
    case 'mute':
    case 'unmute': {
      const device = player.playsHere ? t('DeviceSelector.thisBrowser') : player.activeDevice?.name;
      if (!device) {
        return <p className="text-sm text-muted-foreground">{t('AskMelody.noDevice')}</p>;
      }
      if (props.action === 'volume') {
        return control(`${t('AskMelody.volume', { value: props.value })} · ${device}`, Volume2, () => volumeControl.apply(props.value / 100), Math.round(volumeControl.level * 100) === props.value);
      }
      return control(`${t(`MusicPlayer.${action}`)} · ${device}`, action === 'mute' ? VolumeX : Volume2, volumeControl.toggle, volumeControl.isMuted === (action === 'mute'));
    }
  }

  const rating = action === 'like' || action === 'dislike' || action === 'clearRating';
  const track = rating ? tracks.get(id) : player.currentTrack;
  if (!track) {
    const reason = rating ? (id ? 'AskMelody.trackUnavailable' : 'AskMelody.noTrack') : 'AskMelody.noPlayback';
    return <p className="text-sm text-muted-foreground">{t(reason)}</p>;
  }
  const title = [track.title, artistNames(track.artists, artists)].filter(Boolean).join(' · ');
  if (rating) {
    return <RatingAction id={id} title={title} value={action === 'clearRating' ? null : action} />;
  }
  switch (action) {
    case 'repeatOne':
      return control(`${t('MusicPlayer.repeatOne')} · ${title}`, Repeat1, () => player.setRepeat('one'), repeatMode === 'one');
    case 'pause':
    case 'resume': {
      const playing = action === 'resume';
      return control(`${t(playing ? 'AskMelody.resume' : 'MusicPlayer.pause')} · ${title}`, playing ? Play : Pause, () => player.setPlaying(playing), player.isPlaying === playing);
    }
    case 'seekForward':
    case 'seekBackward': {
      const forward = action === 'seekForward';
      return control(`${t(`AskMelody.${action}`)} · ${title}`, forward ? FastForward : Rewind, () => player.seek(Math.min(playhead.duration || Infinity, playhead.read(serverNow()) + (forward ? 5 : -5))));
    }
    case 'seekTo':
      return control(`${t('AskMelody.seekTo', { time: formatDuration(props.value) })} · ${title}`, Timer, () => player.seek(props.value), false, track.duration > 0 && props.value > track.duration ? t('AskMelody.pastEnd', { time: formatDuration(track.duration) }) : undefined);
  }
}
