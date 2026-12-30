import { useTranslation } from 'react-i18next';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useTrackRatings } from '@/hooks/use-ratings';
import { LikeButton } from '../like-button';
import { NextButton } from './next-button';
import { PlayButton } from './play-button';
import { PreviousButton } from './previous-button';
import { queueBounds } from './queue-bounds';
import { RepeatButton } from './repeat-button';
import { ShuffleButton } from './shuffle-button';

export function TrackLike({ id }: { id: string }) {
  const { isLiked, toggleLike } = useTrackRatings();
  return <LikeButton isLiked={isLiked(id)} toggleLike={() => toggleLike(id)} />;
}

export function PlaybackControls({ variant }: { variant: 'dock' | 'expanded' | 'mini' | 'pip' }) {
  const { t } = useTranslation();
  const { shuffle, repeatMode, queue, toggleShuffle, toggleRepeat, isPlaying, isLoading, currentTrack, playNext, playPrevious, togglePlayPause } = useMusicPlayer();
  const expanded = variant === 'expanded';
  const mini = variant === 'mini';
  const modes = expanded || variant === 'dock';
  const bounds = expanded || mini ? null : queueBounds({ queue, trackId: currentTrack?.id, repeatMode });

  return (
    <div className="player-transport flex items-center justify-center">
      {modes && <ShuffleButton shuffle={shuffle} onToggle={toggleShuffle} label={expanded ? t('NowPlaying.shuffle') : undefined} />}
      {!mini && <PreviousButton disabled={bounds?.canGoPrevious === false} onPrevious={playPrevious} />}
      <PlayButton isPlaying={isPlaying} isLoading={!mini && isLoading} onToggle={togglePlayPause} mobile={expanded || mini} />
      <NextButton disabled={bounds?.canGoNext === false} onNext={playNext} />
      {modes && <RepeatButton repeatMode={repeatMode} onToggle={toggleRepeat} label={expanded ? t('NowPlaying.repeat') : undefined} />}
      {variant === 'pip' && currentTrack && <TrackLike id={currentTrack.id} />}
    </div>
  );
}
