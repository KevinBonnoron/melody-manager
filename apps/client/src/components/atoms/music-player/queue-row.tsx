import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { GripVertical, Loader2, Music2, Pause, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn, formatDuration } from '@/lib/utils';
import type { Album, Track } from '@/shared';

interface Props {
  track: Track;
  position: number;
  album?: Album;
  coverUrl?: string;
  artistName: string;
  current: boolean;
  listened: boolean;
  loading: boolean;
  playing: boolean;
  onSkip: (track: Track) => void;
  onRemove: (trackId: string) => void;
}

export function QueueRow({ track, position, album, coverUrl, artistName, current, listened, loading, playing, onSkip, onRemove }: Props) {
  const { t } = useTranslation();
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: track.id });

  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: contains nested interactive elements (drag handle, remove button), cannot use <button>
    // biome-ignore lint/a11y/noStaticElementInteractions: same reason
    <div
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn('group relative flex w-full items-center gap-2 px-2 py-2.5 rounded-lg cursor-pointer transition-colors text-left', current ? 'bg-primary/10' : 'hover:bg-muted/50', listened && !isDragging && 'opacity-40', isDragging && 'z-10 bg-muted shadow-lg')}
      onClick={() => onSkip(track)}
    >
      <button
        type="button"
        ref={setActivatorNodeRef}
        {...attributes}
        {...listeners}
        aria-label={t('QueueSheet.reorder', { title: track.title })}
        className="relative flex-shrink-0 touch-none cursor-grab active:cursor-grabbing p-1 rounded text-muted-foreground/50 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring after:absolute after:-inset-2.5 after:content-['']"
        onClick={(e) => e.stopPropagation()}
      >
        <GripVertical className="h-4 w-4" />
      </button>

      <span className="w-5 text-xs text-muted-foreground text-right tabular-nums flex-shrink-0 flex items-center justify-end">{current && loading ? <Loader2 className="h-3.5 w-3.5 animate-spin text-primary" /> : current && playing ? <Pause className="h-3.5 w-3.5 text-primary" fill="currentColor" /> : position}</span>

      <div className="relative flex-shrink-0">
        {coverUrl ? (
          <img src={coverUrl} alt={album?.name || 'Album'} className="h-10 w-10 rounded-md object-cover" />
        ) : (
          <div className="h-10 w-10 rounded-md bg-muted flex items-center justify-center">
            <Music2 className="h-5 w-5 text-muted-foreground" />
          </div>
        )}
      </div>

      <div className="flex-1 min-w-0">
        <p className={cn('text-sm font-medium truncate', current ? 'text-primary' : 'text-foreground')}>{track.title}</p>
        <p className="text-xs text-muted-foreground truncate">{artistName}</p>
      </div>

      <span className="text-xs text-muted-foreground tabular-nums flex-shrink-0">{formatDuration(track.duration || 0)}</span>
      <button
        type="button"
        aria-label={t('QueueSheet.remove', { title: track.title })}
        className="relative flex-shrink-0 p-1 rounded-full opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100 transition-all text-muted-foreground/40 hover:text-muted-foreground after:absolute after:-inset-2.5 after:content-['']"
        onClick={(e) => {
          e.stopPropagation();
          onRemove(track.id);
        }}
      >
        <Trash2 className="h-3.5 w-3.5" />
      </button>
    </div>
  );
}
