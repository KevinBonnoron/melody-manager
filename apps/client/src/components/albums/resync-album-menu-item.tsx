import { RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { albumsClient } from '@/clients/albums.client';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import type { Album } from '@/shared';

interface Props {
  album: Album;
}

export function ResyncAlbumMenuItem({ album }: Props) {
  const { t } = useTranslation();
  const [isSyncing, setIsSyncing] = useState(false);
  const handleResync = async () => {
    if (isSyncing) {
      return;
    }

    setIsSyncing(true);
    try {
      await albumsClient.resync(album.id);
      toast.success(t('AlbumActionsMenu.resyncStarted', 'Resync started'));
    } catch {
      toast.error(t('AlbumActionsMenu.resyncError', 'Failed to start resync'));
    } finally {
      setIsSyncing(false);
    }
  };

  return (
    <DropdownMenuItem onSelect={handleResync} disabled={isSyncing}>
      <RefreshCw className="h-4 w-4 mr-2" />
      {t('AlbumActionsMenu.resync', 'Resync chapters')}
    </DropdownMenuItem>
  );
}
