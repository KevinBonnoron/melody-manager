import { Shuffle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useTrackRatings } from '@/hooks/use-ratings';
import { playable } from '@/lib/play-order';
import type { Track } from '@/shared';
import { Button } from '../ui/button';

interface Props {
  tracks: Track[];
}

export function ShufflePlayButton({ tracks }: Props) {
  const { t } = useTranslation();
  const { play } = useMusicPlayer();
  const { isDisliked } = useTrackRatings();
  const canPlay = playable(tracks).some((track) => !isDisliked(track.id));
  const label = t('MusicPlayer.shufflePlay');

  return (
    <Button variant="outline" size="icon" className="h-9 w-9 sm:w-auto sm:px-3" onClick={() => play(tracks, { shuffle: true })} disabled={!canPlay} aria-label={label} title={label}>
      <Shuffle className="h-4 w-4 sm:mr-2" />
      <span className="hidden sm:inline">{label}</span>
    </Button>
  );
}
