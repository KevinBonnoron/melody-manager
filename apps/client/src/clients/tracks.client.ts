import { universalClient, withMethods } from 'universal-client';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import type { TrackPreview } from '@/shared';

export interface TrackEdit {
  title?: string;
  artists?: string[];
  album?: { albumId: string } | { name: string };
  trackNumber?: number | null;
  discNumber?: number | null;
  year?: number | null;
  genres?: string[];
}

export interface TrackEditResult {
  albumId?: string;
  removedAlbumIds: string[];
}

export const tracksClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      addFromUrl: (url: string) => http.post('/tracks/add', { url }),
      previewFromUrl: (url: string, options?: { signal?: AbortSignal }) => http.post<TrackPreview>('/tracks/preview', { url }, options),
      getPeaks: (trackId: string) => http.get<{ peaks: number[] }>(`/tracks/${encodeURIComponent(trackId)}/peaks`),
      update: (ids: string[], set: TrackEdit) => http.patch<TrackEditResult>('/tracks', { ids, set }),
    };
  }),
);
