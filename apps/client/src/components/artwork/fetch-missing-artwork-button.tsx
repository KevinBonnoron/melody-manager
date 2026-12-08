import { ImageDown } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { artworkClient, artworkErrorMessage } from '@/clients/artwork.client';
import { Button } from '@/components/ui/button';
import { Spinner } from '@/components/ui/spinner';

export function FetchMissingArtworkButton() {
  const { t } = useTranslation();
  const [starting, setStarting] = useState(false);
  const start = async () => {
    setStarting(true);
    try {
      await artworkClient.fetchMissing();
      toast.success(t('Artwork.fetchMissing.started'));
    } catch (error) {
      toast.error(artworkErrorMessage(error, t('Artwork.fetchMissing.error')));
    } finally {
      setStarting(false);
    }
  };

  return (
    <Button variant="outline" size="sm" disabled={starting} onClick={start}>
      {starting ? <Spinner /> : <ImageDown />}
      {t('Artwork.fetchMissing.label')}
    </Button>
  );
}
