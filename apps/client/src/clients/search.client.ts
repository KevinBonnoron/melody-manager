import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import type { SearchResponse, SearchType } from '@/shared';

export const searchClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      search: (query: string, type: SearchType, { source, signal }: { source?: string; signal?: AbortSignal } = {}) => http.post<SearchResponse>('/search', { query, type, source }, { signal }),
    };
  }),
);
