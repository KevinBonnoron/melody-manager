import { HeartOff, MoreVertical, Pencil, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useMenuFocus } from '@/hooks/use-menu-focus';
import { useArtistRatings } from '@/hooks/use-ratings';
import { afterMenuCloses } from '@/lib/utils';
import { inspector } from '../editor/inspector-store';
import { SelectMenuItem } from '../editor/select-menu-item';

interface Props {
  artistId: string;
  onDelete?: () => void;
}

export function ArtistActionsMenu({ artistId, onDelete }: Props) {
  const { t } = useTranslation();
  const menuFocus = useMenuFocus();
  const isAdmin = useAuthUser().role === 'admin';
  const { isDisliked, toggleDislike } = useArtistRatings();
  const disliked = isDisliked(artistId);
  if (!isAdmin && disliked) {
    return null;
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" className="h-9 w-9" aria-label={t('ArtistPage.actions')} {...menuFocus.triggerProps}>
          <MoreVertical className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" {...menuFocus.contentProps}>
        {!disliked && (
          <DropdownMenuItem onSelect={() => toggleDislike(artistId)}>
            <HeartOff className="h-4 w-4 mr-2" />
            {t('ArtistPage.dislike')}
          </DropdownMenuItem>
        )}
        {isAdmin && (
          <>
            {!disliked && <DropdownMenuSeparator />}
            <DropdownMenuItem onSelect={() => afterMenuCloses(() => inspector.open('artist', [artistId]))}>
              <Pencil className="h-4 w-4 mr-2" />
              {t('ArtistPage.edit')}
            </DropdownMenuItem>
            <SelectMenuItem label={t('Selection.selectAlbums')} />
            {onDelete && (
              <DropdownMenuItem onSelect={() => afterMenuCloses(onDelete)}>
                <Trash2 className="h-4 w-4 mr-2" />
                {t('ArtistPage.delete')}
              </DropdownMenuItem>
            )}
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
