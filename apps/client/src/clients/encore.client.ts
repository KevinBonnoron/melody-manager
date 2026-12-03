import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import type { Encore, Playlist } from '@/shared';

export const encoreClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    return {
      get: (year?: number) => {
        const params = new URLSearchParams({ tz });
        if (year) {
          params.set('year', String(year));
        }

        return http.get<Encore>(`/encore?${params}`);
      },
      savePlaylist: (body: { year: number; name: string; description: string }) => http.post<Playlist>('/encore/playlist', { ...body, tz }),
    };
  }),
);
