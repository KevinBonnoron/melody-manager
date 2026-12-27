import { FolderCog, HeartOff, MoreVertical, Pencil, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useMenuFocus } from '@/hooks/use-menu-focus';
import { useAlbumRatings } from '@/hooks/use-ratings';
import { useAlbumTracks } from '@/hooks/use-tracks';
import { afterMenuCloses } from '@/lib/utils';
import type { Album } from '@/shared';
import { inspector } from '../editor/inspector-store';
import { SelectMenuItem } from '../editor/select-menu-item';
import { QueueMenuItems } from '../tracks/queue-menu-items';
import { CheckAlbumMenuItem } from './check-album-menu-item';
import { DeleteAlbumDialog } from './delete-album-dialog';
import { DownloadAlbumMenuItem } from './download-album-menu-item';
import { ResyncAlbumMenuItem } from './resync-album-menu-item';

interface Props {
  album: Album;
}

const youtubeOrigin = (origin: string) => origin.includes('youtube.com') || origin.includes('youtu.be');

export function AlbumActionsMenu({ album }: Props) {
  const { t } = useTranslation();
  const menuFocus = useMenuFocus();
  const isAdmin = useAuthUser().role === 'admin';
  const { isDisliked, toggleDislike } = useAlbumRatings();
  const disliked = isDisliked(album.id);
  const { data: tracks = [] } = useAlbumTracks(album.id);
  const canDownload = tracks.some((track) => track.availability !== 'file' && youtubeOrigin(track.origin));
  const hasChapters = tracks.some((track) => track.metadata?.startTime !== undefined);
  if (!isAdmin && disliked) {
    return null;
  }

  return (
    <DeleteAlbumDialog
      album={album}
      trigger={(openDialog) => (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="icon" className="h-9 w-9" aria-label={t('AlbumPage.actions')} {...menuFocus.triggerProps}>
              <MoreVertical className="h-4 w-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" {...menuFocus.contentProps}>
            <QueueMenuItems tracks={tracks} />
            <DropdownMenuSeparator />
            {!disliked && (
              <DropdownMenuItem onSelect={() => toggleDislike(album.id)}>
                <HeartOff className="h-4 w-4 mr-2" />
                {t('AlbumActionsMenu.dislike')}
              </DropdownMenuItem>
            )}
            {isAdmin && (
              <>
                {!disliked && <DropdownMenuSeparator />}
                <DropdownMenuItem onSelect={() => afterMenuCloses(() => inspector.open('album', [album.id]))}>
                  <Pencil className="h-4 w-4 mr-2" />
                  {t('AlbumActionsMenu.edit')}
                </DropdownMenuItem>
                <SelectMenuItem label={t('Selection.selectTracks')} />
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger>
                    <FolderCog className="h-4 w-4 mr-2" />
                    {t('AlbumActionsMenu.files')}
                  </DropdownMenuSubTrigger>
                  <DropdownMenuSubContent>
                    {canDownload && <DownloadAlbumMenuItem album={album} />}
                    {hasChapters && <ResyncAlbumMenuItem album={album} />}
                    <CheckAlbumMenuItem album={album} />
                  </DropdownMenuSubContent>
                </DropdownMenuSub>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => afterMenuCloses(openDialog)}>
                  <Trash2 className="h-4 w-4 mr-2" />
                  {t('AlbumActionsMenu.delete')}
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    />
  );
}
