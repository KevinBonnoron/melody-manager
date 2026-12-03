import { useNavigate } from '@tanstack/react-router';
import { Loader2 } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { encoreClient } from '@/clients/encore.client';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useManualPlaylists } from '@/hooks/use-playlists';
import type { Encore, Playlist } from '@/shared';
import { EncoreStage, EncoreStory } from './encore-story';
import { useEncoreLibrary } from './use-encore-library';

export function EncorePage({ year }: { year?: number }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const lib = useEncoreLibrary();
  const user = useAuthUser();
  const { data: manualPlaylists = [], isLoading: playlistsLoading } = useManualPlaylists();
  const [encore, setEncore] = useState<Encore | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setEncore(null);
    setFailed(false);
    encoreClient
      .get(year)
      .then((data) => !cancelled && setEncore(data))
      .catch(() => !cancelled && setFailed(true));
    return () => {
      cancelled = true;
    };
  }, [year]);

  const close = () => navigate({ to: '/stats' });

  const hasPlays = encore !== null && encore.totalPlays > 0;
  if (hasPlays && lib.ready && !playlistsLoading) {
    const yearPlaylist = (manualPlaylists as unknown as Playlist[]).find((playlist) => playlist.owner === user?.id && playlist.metadata?.encoreYear === encore.year);
    return <EncoreStory key={encore.year} encore={encore} lib={lib} yearPlaylist={yearPlaylist} onClose={close} onYear={(next) => navigate({ to: '/encore', search: { year: next } })} />;
  }

  return (
    <EncoreStage hue={null} onClose={close} label={t('Encore.brand')}>
      <div className="relative z-10 flex h-full flex-col items-center justify-center px-8 text-center">
        <p className="text-xs font-semibold uppercase tracking-[0.3em] text-white/70">{t('Encore.brand')}</p>
        {(!encore || hasPlays) && !failed && <Loader2 className="mt-6 h-8 w-8 animate-spin text-white/80" />}
        {failed && <p className="mt-6 text-lg">{t('Encore.error')}</p>}
        {encore && !hasPlays && (
          <>
            <p className="mt-4 text-6xl font-black">{encore.year}</p>
            <p className="mt-4 max-w-xs text-white/80">{t('Encore.empty')}</p>
          </>
        )}
      </div>
    </EncoreStage>
  );
}
