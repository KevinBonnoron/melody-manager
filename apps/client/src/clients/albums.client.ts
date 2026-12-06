import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import type { AlbumType } from '@/shared';

export interface AlbumEdit {
  name?: string;
  artists?: string[];
  year?: number | null;
  type?: AlbumType | '';
}

export const albumsClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      addFromUrl: (url: string) => http.post('/albums/add', { url }),
      download: (albumId: string) => http.post(`/albums/${albumId}/download`, {}),
      resync: (albumId: string) => http.post<{ taskId: string }>(`/albums/${albumId}/resync`, {}),
      check: (albumId: string) => http.post<{ checked: number; changed: number; lost: number }>(`/albums/${albumId}/check`, {}),
      updateMany: (ids: string[], set: AlbumEdit) => http.patch<{ success: boolean }>('/albums', { ids, set }),
      merge: (albumId: string, into: string) => http.post(`/albums/${albumId}/merge`, { into }),
    };
  }),
);
