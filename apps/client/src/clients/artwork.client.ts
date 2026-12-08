import { HttpError, universalClient, withMethods } from 'universal-client';
import { handleRevokedSession } from '@/lib/auth-session';
import { withHttpDelegate } from '@/lib/client';
import { config } from '@/lib/config';
import { pb } from '@/lib/pocketbase';
import type { Task } from '@/shared';

export type ArtworkKind = 'album' | 'artist';

export type ArtworkSource = 'coverartarchive' | 'deezer' | 'wikimedia' | 'youtube' | 'spotify' | 'soundcloud' | 'bandcamp';

export interface ArtworkCandidate {
  source: ArtworkSource;
  url: string;
  thumbUrl: string;
  title: string;
  subtitle?: string;
  width?: number;
  height?: number;
  score: number;
}

export interface ArtworkTarget {
  albums?: string[];
  artists?: string[];
}

const collections = { album: 'albums', artist: 'artists' } as const;

const coverPath = (kind: ArtworkKind, id: string) => `/${collections[kind]}/${encodeURIComponent(id)}/cover`;

export const artworkClient = universalClient(
  withHttpDelegate(config.server.url),
  withMethods(({ http }) => {
    return {
      candidates: (kind: ArtworkKind, id: string, options?: { signal?: AbortSignal }) => http.get<{ candidates: ArtworkCandidate[] }>(`/${collections[kind]}/${encodeURIComponent(id)}/artwork`, options),
      setFromUrl: (kind: ArtworkKind, id: string, url: string) => http.put<{ success: boolean }>(coverPath(kind, id), { url }),
      upload: async (kind: ArtworkKind, id: string, blob: Blob) => {
        const form = new FormData();
        form.append('cover', blob, blob instanceof File ? blob.name : 'cover');
        const response = await fetch(`${config.server.url}${coverPath(kind, id)}`, { method: 'PUT', headers: { Authorization: `Bearer ${pb.authStore.token}` }, body: form });
        if (!response.ok) {
          if (response.status === 401) {
            handleRevokedSession();
          }
          throw new Error(await readServerMessage(response));
        }
      },
      remove: (kind: ArtworkKind, id: string) => http.delete<void>(coverPath(kind, id)),
      fetchMissing: (target?: ArtworkTarget) => http.post<Task>('/artwork/missing', target ?? {}),
    };
  }),
);

async function readServerMessage(response: Response) {
  try {
    const body = (await response.json()) as { message?: unknown };
    if (typeof body.message === 'string' && body.message !== '') {
      return body.message;
    }
  } catch {}

  return `artwork upload failed: ${response.status}`;
}

export function artworkErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof HttpError && typeof error.body === 'object' && error.body !== null) {
    const { message } = error.body as { message?: unknown };
    if (typeof message === 'string' && message !== '') {
      return message;
    }
  }

  return error instanceof Error && error.message !== '' ? error.message : fallback;
}
