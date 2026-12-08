import { Download } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { albumsClient } from '@/clients/albums.client';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import type { Album } from '@/shared';

interface Props {
  album: Album;
}

export function DownloadAlbumMenuItem({ album }: Props) {
  const { t } = useTranslation();
  const [isDownloading, setIsDownloading] = useState(false);

  const handleDownload = async () => {
    if (isDownloading) {
      return;
    }

    setIsDownloading(true);
    try {
      await albumsClient.download(album.id);
      toast.success(t('AlbumActionsMenu.downloadStarted', 'Download started'));
    } catch {
      toast.error(t('AlbumActionsMenu.downloadError'));
    } finally {
      setIsDownloading(false);
    }
  };

  return (
    <DropdownMenuItem onSelect={handleDownload} disabled={isDownloading}>
      <Download className="h-4 w-4 mr-2" />
      {t('AlbumActionsMenu.download')}
    </DropdownMenuItem>
  );
}
