import { type Announcements, closestCenter, DndContext, type DragEndEvent, KeyboardSensor, type Modifier, PointerSensor, useSensor, useSensors } from '@dnd-kit/core';
import { SortableContext, sortableKeyboardCoordinates, verticalListSortingStrategy } from '@dnd-kit/sortable';
import { ListMusic, ListPlus, ListX, Music2, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PlaylistFormSheet } from '@/components/playlists/playlist-form-sheet';
import { Button } from '@/components/ui/button';
import { Sheet, SheetClose, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { artistNames, useAlbumsById, useArtistsById } from '@/hooks/use-library-index';
import { getAlbumCoverUrl } from '@/lib/cover-url';
import { moveOf } from '@/lib/queue-order';
import { QueueRow } from './queue-row';

interface QueueSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  elevated?: boolean;
}

const vertical: Modifier = ({ transform }) => ({ ...transform, x: 0 });

export function QueueSheet({ open, onOpenChange, elevated }: QueueSheetProps) {
  const { t } = useTranslation();
  const { queue, currentTrack, isLoading, isPlaying, removeFromQueue, clearQueue, skipTo, moveInQueue } = useMusicPlayer();
  const albumsById = useAlbumsById();
  const artistsById = useArtistsById();
  const [saveOpen, setSaveOpen] = useState(false);
  const [list, setList] = useState<HTMLDivElement | null>(null);
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }), useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }));
  const ids = queue.map((track) => track.id);
  const currentIndex = ids.indexOf(currentTrack?.id ?? '');
  const titleOf = (id: string | number) => queue.find((track) => track.id === id)?.title ?? '';
  const positionOf = (id: string | number) => ids.indexOf(String(id)) + 1;

  const announcements: Announcements = {
    onDragStart: ({ active }) => t('QueueSheet.dragStart', { title: titleOf(active.id), position: positionOf(active.id), count: ids.length }),
    onDragOver: ({ active, over }) => (over ? t('QueueSheet.dragOver', { title: titleOf(active.id), position: positionOf(over.id), count: ids.length }) : undefined),
    onDragEnd: ({ active, over }) => (over ? t('QueueSheet.dragEnd', { title: titleOf(active.id), position: positionOf(over.id), count: ids.length }) : t('QueueSheet.dragCancel', { title: titleOf(active.id) })),
    onDragCancel: ({ active }) => t('QueueSheet.dragCancel', { title: titleOf(active.id) }),
  };

  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over) {
      return;
    }
    const move = moveOf(ids, ids.indexOf(String(active.id)), ids.indexOf(String(over.id)));
    if (move) {
      moveInQueue(move.trackId, move.before);
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" showCloseButton={false} className={`w-full sm:w-[420px] p-0 flex flex-col ${elevated ? 'z-[200]' : ''}`} overlayClassName={elevated ? 'z-[200]' : undefined}>
        <SheetHeader className="shrink-0 flex-row items-center justify-between gap-2 border-b border-border/50 px-4 py-4">
          <div className="flex min-w-0 items-center gap-3">
            <ListMusic className="hidden size-5 shrink-0 min-[360px]:block" />
            <div>
              <SheetTitle className="text-base">{t('QueueSheet.title')}</SheetTitle>
              <SheetDescription>{t('QueueSheet.tracksCount', { count: queue.length })}</SheetDescription>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {queue.length > 0 && (
              <>
                <Button variant="ghost" size="icon-sm" onClick={() => setSaveOpen(true)} aria-label={t('QueueSheet.saveAsPlaylist')} title={t('QueueSheet.saveAsPlaylist')} className="text-muted-foreground hover:text-foreground">
                  <ListPlus />
                </Button>
                <Button variant="ghost" size="icon-sm" onClick={clearQueue} aria-label={t('QueueSheet.clearAll')} title={t('QueueSheet.clearAll')} className="text-muted-foreground hover:text-destructive">
                  <ListX />
                </Button>
                <span className="mx-1 h-4 w-px bg-border" />
              </>
            )}
            <SheetClose asChild>
              <Button variant="ghost" size="icon-sm" aria-label={t('common.close')} title={t('common.close')} className="text-muted-foreground hover:text-foreground">
                <X />
              </Button>
            </SheetClose>
          </div>
        </SheetHeader>

        <div ref={setList} className="flex-1 overflow-y-auto">
          {queue.length === 0 ? (
            <div className="flex flex-col items-center justify-center h-full text-muted-foreground px-6">
              <Music2 className="h-16 w-16 mb-4 opacity-50" />
              <p className="text-lg font-medium">{t('QueueSheet.emptyTitle')}</p>
              <p className="text-sm text-center mt-2">{t('QueueSheet.emptyDescription')}</p>
            </div>
          ) : (
            <DndContext sensors={sensors} collisionDetection={closestCenter} modifiers={[vertical]} onDragEnd={onDragEnd} accessibility={{ container: list ?? undefined, announcements, screenReaderInstructions: { draggable: t('QueueSheet.dragInstructions') } }}>
              <SortableContext items={ids} strategy={verticalListSortingStrategy}>
                <div className="py-1 px-1">
                  {queue.map((track, index) => {
                    const album = albumsById.get(track.album);
                    return (
                      <QueueRow
                        key={track.id}
                        track={track}
                        position={index + 1}
                        album={album}
                        coverUrl={album ? getAlbumCoverUrl(album) : undefined}
                        artistName={artistNames(track.artists, artistsById) || 'Unknown Artist'}
                        current={index === currentIndex}
                        listened={currentIndex > -1 && index < currentIndex}
                        loading={isLoading}
                        playing={isPlaying}
                        onSkip={skipTo}
                        onRemove={removeFromQueue}
                      />
                    );
                  })}
                </div>
              </SortableContext>
            </DndContext>
          )}
        </div>

        {saveOpen && <PlaylistFormSheet elevated={elevated} onClose={() => setSaveOpen(false)} trackIds={ids} title={t('QueueSheet.saveTitle')} description={t('QueueSheet.saveDescription', { count: ids.length })} />}
      </SheetContent>
    </Sheet>
  );
}
