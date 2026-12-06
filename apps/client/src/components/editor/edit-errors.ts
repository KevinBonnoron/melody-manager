import { HttpError } from 'universal-client';

export interface EditConflict {
  code: 'artist_exists' | 'album_exists';
  conflictId: string;
}

export function conflictOf(error: unknown): EditConflict | null {
  if (!(error instanceof HttpError) || error.status !== 409 || typeof error.body !== 'object' || error.body === null) {
    return null;
  }

  const { code, conflictId } = error.body as { code?: unknown; conflictId?: unknown };
  return (code === 'artist_exists' || code === 'album_exists') && typeof conflictId === 'string' ? { code, conflictId } : null;
}

export function editErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof HttpError && typeof error.body === 'object' && error.body !== null) {
    const { message } = error.body as { message?: unknown };
    if (typeof message === 'string' && message !== '') {
      return message;
    }
  }

  return error instanceof Error && error.message !== '' ? error.message : fallback;
}
