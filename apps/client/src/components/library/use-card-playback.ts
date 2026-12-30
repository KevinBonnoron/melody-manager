import { useTranslation } from 'react-i18next';
import { useMusicPlayer } from '@/contexts/music-player-context';
import type { Track } from '@/shared';

const actions = {
  album: { play: 'AlbumPage.playAlbum', pause: 'AlbumPage.pauseAlbum', resume: 'AlbumPage.resumeAlbum' },
  playlist: { play: 'PlaylistPage.play', pause: 'PlaylistPage.pause', resume: 'PlaylistPage.resume' },
} as const;

export function useCardPlayback(kind: keyof typeof actions, current: boolean, tracks: Track[]) {
  const { t } = useTranslation();
  const { play, isPlaying, isLoading, togglePlayPause } = useMusicPlayer();
  const loading = current && isLoading;
  const playing = current && isPlaying;
  const available = tracks.some((track) => track.availability !== 'none');
  const label = loading ? t('MusicPlayer.loadingPlayback') : t(actions[kind][current ? (playing ? 'pause' : 'resume') : 'play']);
  const onToggle = () => {
    if (current) {
      togglePlayPause();
    } else {
      play(tracks.filter((track) => track.availability !== 'none'));
    }
  };
  return { current, loading, playing, available, label, onToggle };
}
