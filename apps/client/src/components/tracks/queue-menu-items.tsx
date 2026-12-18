import { ListEnd, ListStart } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useTrackRatings } from '@/hooks/use-ratings';
import { type QueuePlacement, queueable } from '@/lib/queue-order';
import type { Track } from '@/shared';

interface Props {
  tracks: Track[];
}

export function QueueMenuItems({ tracks }: Props) {
  const { t } = useTranslation();
  const { addToQueue } = useMusicPlayer();
  const { isDisliked } = useTrackRatings();
  const playable = queueable(tracks, isDisliked);
  const queue = (at: QueuePlacement) => {
    addToQueue(playable, at);
    toast.success(t(at === 'next' ? 'QueueActions.playingNext' : 'QueueActions.queued', { count: playable.length }));
  };

  return (
    <>
      <DropdownMenuItem disabled={playable.length === 0} onSelect={() => queue('next')}>
        <ListStart className="h-4 w-4 mr-2" />
        {t('QueueActions.playNext')}
      </DropdownMenuItem>
      <DropdownMenuItem disabled={playable.length === 0} onSelect={() => queue('end')}>
        <ListEnd className="h-4 w-4 mr-2" />
        {t('QueueActions.addToQueue')}
      </DropdownMenuItem>
    </>
  );
}
