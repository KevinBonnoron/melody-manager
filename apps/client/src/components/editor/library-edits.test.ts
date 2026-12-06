import type { Genre } from '@/shared';
import { beforeEach, describe, expect, it, mock } from 'bun:test';

const refetches = { albums: 0, genres: 0 };
let failAlbums = false;
let releaseAlbums: Promise<void> = Promise.resolve();
let response: { albumId?: string; removedAlbumIds: string[] } = { removedAlbumIds: [] };

const stubCollection = (refetch: () => Promise<void>) => ({ utils: { refetch }, update: () => ({ mutations: [] }) });
const stubReads = { during: <T>(read: () => Promise<T>) => read() };

mock.module('@/lib/pocketbase', () => ({
  pb: { collection: () => ({ subscribe: async () => async () => {} }) },
}));
mock.module('@/clients/albums.client', () => ({ albumsClient: {} }));
mock.module('@/clients/artists.client', () => ({ artistsClient: {} }));
mock.module('@/clients/tracks.client', () => ({ tracksClient: { update: async () => response } }));
mock.module('@/collections/album.collection', () => ({
  albumReads: stubReads,
  albumCollection: stubCollection(async () => {
    refetches.albums += 1;
    await releaseAlbums;
    if (failAlbums) {
      throw new Error('offline');
    }
  }),
}));
mock.module('@/collections/artist.collection', () => ({ artistReads: stubReads, artistCollection: stubCollection(async () => {}) }));
mock.module('@/collections/genre.collection', () => ({
  genreReads: stubReads,
  genreCollection: stubCollection(async () => {
    refetches.genres += 1;
  }),
}));
mock.module('@/collections/track.collection', () => ({ trackReads: stubReads, trackCollection: stubCollection(async () => {}) }));

// Imported after the mocks: `mock.module` is not hoisted above static imports.
const { editTracks } = await import('./library-edits');

const known = new Map<string, Genre>([['g1', { id: 'g1', name: 'Rock' } as Genre]]);

beforeEach(() => {
  refetches.albums = 0;
  refetches.genres = 0;
  failAlbums = false;
  releaseAlbums = Promise.resolve();
  response = { removedAlbumIds: [] };
});

describe('editTracks reconciliation', () => {
  it('leaves the album and genre collections alone for a track-only edit', async () => {
    await editTracks(['t1'], { title: 'Renamed', genres: ['Rock'] }, known);
    expect(refetches).toEqual({ albums: 0, genres: 0 });
  });

  it('reloads the albums before reporting a move, so the destination and the removed album are known', async () => {
    response = { albumId: 'new', removedAlbumIds: ['old'] };
    let release: () => void = () => {};
    releaseAlbums = new Promise<void>((resolve) => (release = resolve));
    let done = false;
    const edit = editTracks(['t1'], { album: { name: 'Fresh' } }, known).then((result) => {
      done = true;
      return result;
    });
    for (let i = 0; i < 20; i++) {
      await Promise.resolve();
    }
    expect(refetches.albums).toBe(1);
    expect(done).toBe(false);
    release();
    expect(await edit).toEqual({ albumId: 'new', removedAlbumIds: ['old'] });
    expect(refetches.genres).toBe(0);
  });

  it('reloads the genres only when the server creates one', async () => {
    await editTracks(['t1'], { genres: ['Rock', 'Jazz'] }, known);
    expect(refetches).toEqual({ albums: 0, genres: 1 });
  });

  it('still reports the saved edit when a reload fails', async () => {
    failAlbums = true;
    response = { albumId: 'b', removedAlbumIds: [] };
    expect(await editTracks(['t1'], { album: { albumId: 'b' } }, known)).toEqual(response);
    expect(refetches.albums).toBe(1);
  });
});
