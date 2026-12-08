import { useNavigate, useRouter } from '@tanstack/react-router';

export function useLeaveRemoved() {
  const navigate = useNavigate();
  const router = useRouter();
  const trimmed = (path: string) => path.replace(/\/$/, '');

  return (kind: 'album' | 'artist', removedIds: readonly string[], targetId: string) => {
    const current = trimmed(router.latestLocation.pathname);
    for (const id of removedIds) {
      const path = kind === 'album' ? router.buildLocation({ to: '/albums/$albumId', params: { albumId: id } }).pathname : router.buildLocation({ to: '/artists/$artistId', params: { artistId: id } }).pathname;
      if (trimmed(path) === current) {
        if (kind === 'album') {
          navigate({ to: '/albums/$albumId', params: { albumId: targetId } });
        } else {
          navigate({ to: '/artists/$artistId', params: { artistId: targetId } });
        }
        return;
      }
    }
  };
}
