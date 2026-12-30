import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MediaCard } from '@/components/library/media-card';
import { useTheme } from '@/providers/ThemeProvider';

interface Props {
  onClick: () => void;
}

export function NewPlaylistCard({ onClick }: Props) {
  const { t } = useTranslation();
  const { skin } = useTheme();
  return (
    <button type="button" onClick={onClick} className="block h-full w-full text-left">
      <MediaCard kind="create" skin={skin} artwork={<Plus />} title={t('CreatePlaylist.create')} />
    </button>
  );
}
