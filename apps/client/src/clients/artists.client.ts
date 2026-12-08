import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';

export interface ArtistEdit {
  name?: string;
  bio?: string;
}

export const artistsClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      addFromUrl: (url: string) => http.post('/artists/add', { url }),
      update: (artistId: string, set: ArtistEdit) => http.patch<{ success: boolean }>(`/artists/${artistId}`, set),
      merge: (artistId: string, into: string) => http.post<{ success: boolean }>(`/artists/${artistId}/merge`, { into }),
    };
  }),
);
