import { Image as ImageIcon, Merge, Pencil, Trash2, X } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { albumsClient } from '@/clients/albums.client';
import { artistsClient } from '@/clients/artists.client';
import { artworkClient } from '@/clients/artwork.client';
import { trackCollection } from '@/collections/track.collection';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { useAlbumsById, useArtistsById, useTracksById } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { cn } from '@/lib/utils';
import { editErrorMessage } from './edit-errors';
import { inspector, useInspectorState } from './inspector-store';
import { MergeDialog } from './merge-dialog';
import { selection, usePageKind, useSelection, useSelectionMode } from './selection';
import { useLeaveRemoved } from './use-leave-removed';

export function SelectionBar() {
  const { t } = useTranslation();
  const { kind, ids, total } = useSelection();
  const mode = useSelectionMode();
  const pageKind = usePageKind();
  const inspecting = useInspectorState().target !== null;
  const { track: currentTrack, isRemote } = useNowPlaying();
  const tracksById = useTracksById();
  const albumsById = useAlbumsById();
  const artistsById = useArtistsById();

  useEffect(() => {
    if (kind === 'track') {
      selection.retain(kind, tracksById);
    } else if (kind === 'album') {
      selection.retain(kind, albumsById);
    } else if (kind === 'artist') {
      selection.retain(kind, artistsById);
    }
  }, [kind, tracksById, albumsById, artistsById]);

  if (!mode || inspecting) {
    return null;
  }

  const hasPlayer = Boolean(currentTrack) || isRemote;
  return (
    <section aria-label={t('Selection.label')} className={cn('fixed left-1/2 z-40 w-max max-w-[calc(100%-1.5rem)] -translate-x-1/2 animate-in fade-in-0 slide-in-from-bottom-2', hasPlayer ? 'bottom-[7.75rem] md:bottom-[8.5rem]' : 'bottom-[4.25rem] md:bottom-6')}>
      <div className={cn('flex items-center gap-2 rounded-xl border border-primary-border bg-card/[0.96] py-2 pr-2 shadow-[0_12px_40px_rgba(0,0,0,0.4)] backdrop-blur-[24px]', ids.length > 0 ? 'pl-1.5' : 'pl-4')}>
        {ids.length > 0 && (
          <Button type="button" variant="ghost" size="icon-sm" aria-label={t('Selection.clear')} title={t('Selection.clear')} onClick={selection.clear}>
            <X />
          </Button>
        )}
        <span className="text-sm font-medium tabular-nums whitespace-nowrap" aria-live="polite">
          {ids.length === 0 ? t(`Selection.hint.${pageKind ?? 'any'}`) : t('Selection.count', { count: ids.length })}
        </span>
        {ids.length === 0 && pageKind && (
          <Button type="button" variant="link" size="sm" className="px-1 whitespace-nowrap" onClick={() => selection.selectAll(pageKind)}>
            {t('Selection.selectAllShort')}
          </Button>
        )}
        {kind !== null && total > ids.length && (
          <Button type="button" variant="link" size="sm" className="px-1 whitespace-nowrap" onClick={() => selection.selectAll(kind)}>
            {t('Selection.selectAll', { count: total })}
          </Button>
        )}
        <div className="ml-auto flex items-center gap-1">
          {kind === 'track' && <TrackActions ids={ids} />}
          {kind === 'album' && <AlbumActions ids={ids} />}
          {kind === 'artist' && <ArtistActions ids={ids} />}
          <Button type="button" variant="ghost" size="sm" onClick={selection.exitMode}>
            {t('Selection.done')}
          </Button>
        </div>
      </div>
    </section>
  );
}

function BarButton({ icon, label, onClick, destructive }: { icon: ReactNode; label: string; onClick: () => void; destructive?: boolean }) {
  return (
    <Button type="button" variant={destructive ? 'ghost' : 'secondary'} size="sm" aria-label={label} title={label} className={cn(destructive && 'text-destructive hover:text-destructive')} onClick={onClick}>
      {icon}
      <span className="hidden sm:inline">{label}</span>
    </Button>
  );
}

function TrackActions({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const remove = async () => {
    setDeleting(true);
    try {
      await trackCollection.delete(ids).isPersisted.promise;
      toast.success(t('Selection.tracksDeleted', { count: ids.length }));
      selection.exitMode();
    } catch {
      toast.error(t('TrackActionsMenu.deleteError'));
    } finally {
      setDeleting(false);
      setConfirming(false);
    }
  };

  return (
    <>
      <BarButton icon={<Pencil />} label={t('Selection.edit')} onClick={() => inspector.open('track', ids)} />
      <BarButton destructive icon={<Trash2 />} label={t('Selection.delete')} onClick={() => setConfirming(true)} />
      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Selection.deleteTracksTitle', { count: ids.length })}</AlertDialogTitle>
            <AlertDialogDescription>{t('Selection.deleteTracksDescription', { count: ids.length })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('Editor.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={deleting}
              onClick={(event) => {
                event.preventDefault();
                remove();
              }}
            >
              {deleting ? t('TrackActionsMenu.deleting') : t('Selection.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}

async function fetchArtwork(target: { albums: string[] } | { artists: string[] }, started: string, failed: string) {
  const ids = 'albums' in target ? target.albums : target.artists;
  try {
    await artworkClient.fetchMissing(target);
    toast.success(started);
    if (selection.get().ids === ids) {
      selection.exitMode();
    }
  } catch (error) {
    toast.error(editErrorMessage(error, failed));
  }
}

function AlbumActions({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const leaveRemoved = useLeaveRemoved();
  const [mergeOpen, setMergeOpen] = useState(false);

  return (
    <>
      <BarButton icon={<Pencil />} label={t('Selection.edit')} onClick={() => inspector.open('album', ids)} />
      <BarButton icon={<ImageIcon />} label={t('Selection.fetchArtwork')} onClick={() => fetchArtwork({ albums: ids }, t('Selection.artworkStarted'), t('Selection.artworkError'))} />
      {ids.length > 1 && <BarButton icon={<Merge />} label={t('Selection.merge')} onClick={() => setMergeOpen(true)} />}
      <MergeDialog
        kind="album"
        open={mergeOpen}
        onOpenChange={setMergeOpen}
        ids={ids}
        onMerge={async (sourceId, keepId) => {
          await albumsClient.merge(sourceId, keepId);
        }}
        onMerged={(merged, keepId, error) => {
          if (error !== null) {
            toast.error(editErrorMessage(error, t('Editor.mergeError')));
          }
          if (merged.length > 0) {
            toast.success(t('Selection.albumsMerged', { count: merged.length }));
            leaveRemoved('album', merged, keepId);
            selection.exitMode();
          }
        }}
      />
    </>
  );
}

function ArtistActions({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const leaveRemoved = useLeaveRemoved();
  const [mergeOpen, setMergeOpen] = useState(false);

  return (
    <>
      {ids.length === 1 && <BarButton icon={<Pencil />} label={t('Selection.edit')} onClick={() => inspector.open('artist', ids)} />}
      {ids.length > 1 && <BarButton icon={<Merge />} label={t('Selection.merge')} onClick={() => setMergeOpen(true)} />}
      <BarButton icon={<ImageIcon />} label={t('Selection.fetchArtwork')} onClick={() => fetchArtwork({ artists: ids }, t('Selection.artworkStarted'), t('Selection.artworkError'))} />
      <MergeDialog
        kind="artist"
        open={mergeOpen}
        onOpenChange={setMergeOpen}
        ids={ids}
        onMerge={async (sourceId, keepId) => {
          await artistsClient.merge(sourceId, keepId);
        }}
        onMerged={(merged, keepId, error) => {
          if (error !== null) {
            toast.error(editErrorMessage(error, t('Editor.mergeError')));
          }
          if (merged.length > 0) {
            toast.success(t('Selection.artistsMerged', { count: merged.length }));
            leaveRemoved('artist', merged, keepId);
            selection.exitMode();
          }
        }}
      />
    </>
  );
}
