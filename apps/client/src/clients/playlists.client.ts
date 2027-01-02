import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import { pb } from '@/lib/pocketbase';
import type { Playlist } from '@/shared';

export const playlistsClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      addFromUrl: (url: string) => http.post('/playlists/add', { url }),
      create: (body: { name: string; description?: string; trackIds?: string[] }) => http.post<Playlist>('/playlists', body),
      update: (id: string, data: { name?: string; description?: string; tracks?: string[] }) => http.put(`/playlists/${id}`, data),
      delete: (id: string) => http.delete(`/playlists/${id}`),
      addTracks: (id: string, trackIds: string[]) => http.post(`/playlists/${id}/tracks`, { trackIds }),
      moveTrack: (id: string, trackId: string, position: number, expectedTracks: string[]) => http.put(`/playlists/${id}/tracks/${trackId}`, { position, expectedTracks }),
      removeTrack: (id: string, trackId: string) => http.delete(`/playlists/${id}/tracks/${trackId}`),
    };
  }),
);

export async function uploadPlaylistCover(id: string, cover: Blob) {
  const form = new FormData();
  form.append('cover', cover, 'cover.png');
  const response = await fetch(`${config.server.url}/playlists/${id}/cover`, { method: 'PUT', headers: { Authorization: `Bearer ${pb.authStore.token}` }, body: form });
  if (!response.ok) {
    throw new Error(`cover upload failed: ${response.status}`);
  }
}
