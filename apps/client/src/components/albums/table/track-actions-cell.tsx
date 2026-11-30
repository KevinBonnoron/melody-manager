import { useNavigate, useRouter } from '@tanstack/react-router';
import { Check, Disc3, Heart, HeartOff, ListPlus, MoreVertical, Plus, Share2, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { playlistsClient } from '@/clients/playlists.client';
import { tracksClient } from '@/clients/tracks.client';
import { trackCollection } from '@/collections/track.collection';
import { AlbumPickerDialog } from '@/components/albums/album-picker-dialog';
import { CreatePlaylistDialog } from '@/components/playlists/create-playlist-dialog';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useMenuFocus } from '@/hooks/use-menu-focus';
import { useManualPlaylists } from '@/hooks/use-playlists';
import { useTrackRatings } from '@/hooks/use-ratings';
import { afterMenuCloses, cn } from '@/lib/utils';
import type { Track } from '@/shared';
import { Button } from '../../ui/button';
import { ShareTrackDialog } from './share-track-dialog';

interface Props {
  track: Track;
}

export function TrackActionsCell({ track }: Props) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const router = useRouter();
  const menuFocus = useMenuFocus();
  const { isLiked, isDisliked, toggleLike, toggleDislike } = useTrackRatings();
  const user = useAuthUser();
  const isAdmin = user.role === 'admin';
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
  const [createPlaylistOpen, setCreatePlaylistOpen] = useState(false);
  const [moveOpen, setMoveOpen] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const liked = isLiked(track.id);
  const { data: playlists = [] } = useManualPlaylists();
  const addToPlaylist = async (id: string, name: string) => {
    try {
      await playlistsClient.addTracks(id, [track.id]);
      toast.success(t('CreatePlaylist.added', { name }));
    } catch {
      toast.error(t('CreatePlaylist.addError'));
    }
  };
  const disliked = isDisliked(track.id);
  const canShare = track.availability !== 'none';
  const handleDelete = async () => {
    setIsDeleting(true);
    try {
      await trackCollection.delete(track.id).isPersisted.promise;
      toast.success(t('TrackActionsMenu.deleteSuccess', { title: track.title }));
    } catch {
      toast.error(t('TrackActionsMenu.deleteError'));
    } finally {
      setIsDeleting(false);
      setDeleteDialogOpen(false);
    }
  };

  return (
    <>
      <div className="flex items-center gap-0.5">
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              aria-label={liked ? t('TrackActionsMenu.unlike') : t('TrackActionsMenu.like')}
              aria-pressed={liked}
              onClick={(e) => {
                e.stopPropagation();
                toggleLike(track.id);
              }}
            >
              <Heart className={cn('h-4 w-4', liked ? 'fill-primary text-primary' : 'text-muted-foreground')} />
            </Button>
          </TooltipTrigger>
          <TooltipContent>{liked ? t('TrackActionsMenu.unlike') : t('TrackActionsMenu.like')}</TooltipContent>
        </Tooltip>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="h-8 w-8" aria-label={t('TrackActionsMenu.actions')} onClick={(e) => e.stopPropagation()} {...menuFocus.triggerProps}>
              <MoreVertical className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()} {...menuFocus.contentProps}>
            <DropdownMenuItem onSelect={() => toggleDislike(track.id)}>
              <HeartOff className={cn('h-4 w-4 mr-2', disliked && 'text-destructive')} />
              {disliked ? t('TrackActionsMenu.undislike') : t('TrackActionsMenu.dislike')}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <ListPlus className="h-4 w-4 mr-2" />
                {t('CreatePlaylist.addTo')}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                {playlists.map((playlist) => {
                  const alreadyIn = playlist.tracks?.includes(track.id) ?? false;
                  return (
                    <DropdownMenuItem key={playlist.id} disabled={alreadyIn || playlist.owner !== user.id} onSelect={() => addToPlaylist(playlist.id, playlist.name)}>
                      {alreadyIn && <Check className="h-4 w-4 mr-2" />}
                      {playlist.name}
                    </DropdownMenuItem>
                  );
                })}
                {playlists.length > 0 && <DropdownMenuSeparator />}
                <DropdownMenuItem onSelect={() => afterMenuCloses(() => setCreatePlaylistOpen(true))}>
                  <Plus className="h-4 w-4 mr-2" />
                  {t('CreatePlaylist.newOne')}
                </DropdownMenuItem>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSeparator />
            <ShareTrackDialog track={track}>
              <DropdownMenuItem disabled={!canShare} onSelect={(e) => e.preventDefault()}>
                <Share2 className="h-4 w-4 mr-2" />
                {t('TrackActionsMenu.share')}
              </DropdownMenuItem>
            </ShareTrackDialog>
            {isAdmin && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => afterMenuCloses(() => setMoveOpen(true))}>
                  <Disc3 className="h-4 w-4 mr-2" />
                  {t('TrackActionsMenu.move')}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => afterMenuCloses(() => setDeleteDialogOpen(true))}>
                  <Trash2 className="h-4 w-4 mr-2" />
                  {t('TrackActionsMenu.delete')}
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <CreatePlaylistDialog open={createPlaylistOpen} onOpenChange={setCreatePlaylistOpen} trackIds={[track.id]} />

      {isAdmin && (
        <AlbumPickerDialog
          open={moveOpen}
          onOpenChange={setMoveOpen}
          title={t('TrackActionsMenu.moveTitle', { title: track.title })}
          description={t('TrackActionsMenu.moveDescription')}
          excludeId={track.album}
          preferArtistId={track.artists[0]}
          allowNew
          onPick={async (target) => {
            try {
              const sourceAlbumId = track.album;
              const result = await tracksClient.move([track.id], target);
              const sourcePath = router.buildLocation({ to: '/albums/$albumId', params: { albumId: sourceAlbumId } }).pathname;
              if (result.removedAlbumIds.includes(sourceAlbumId) && router.latestLocation.pathname.replace(/\/$/, '') === sourcePath.replace(/\/$/, '')) {
                navigate({ to: '/albums/$albumId', params: { albumId: result.albumId } });
              }
              toast.success(t('TrackActionsMenu.moved', { title: track.title }));
            } catch (error) {
              toast.error(error instanceof Error ? error.message : t('TrackActionsMenu.moveError'));
              throw error;
            }
          }}
        />
      )}

      {isAdmin && (
        <AlertDialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{t('TrackActionsMenu.deleteConfirmTitle')}</AlertDialogTitle>
              <AlertDialogDescription>{t('TrackActionsMenu.deleteConfirmDescription', { title: track.title })}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel disabled={isDeleting}>{t('TrackActionsMenu.cancel')}</AlertDialogCancel>
              <AlertDialogAction variant="destructive" onClick={handleDelete} disabled={isDeleting}>
                {isDeleting ? t('TrackActionsMenu.deleting') : t('TrackActionsMenu.delete')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </>
  );
}
