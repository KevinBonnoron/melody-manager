import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import type { Encore } from '@/shared';

export const encoreClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      get: (year?: number) => {
        const params = new URLSearchParams({ tz: Intl.DateTimeFormat().resolvedOptions().timeZone });
        if (year) {
          params.set('year', String(year));
        }

        return http.get<Encore>(`/encore?${params}`);
      },
    };
  }),
);
