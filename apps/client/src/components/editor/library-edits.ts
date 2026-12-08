import { type AlbumEdit, albumsClient } from '@/clients/albums.client';
import { type ArtistEdit, artistsClient } from '@/clients/artists.client';
import { type TrackEdit, type TrackEditResult, tracksClient } from '@/clients/tracks.client';
import { albumCollection, albumReads } from '@/collections/album.collection';
import { artistCollection, artistReads } from '@/collections/artist.collection';
import { genreCollection, genreReads } from '@/collections/genre.collection';
import { trackCollection, trackReads } from '@/collections/track.collection';
import { pb } from '@/lib/pocketbase';
import type { Genre } from '@/shared';
import { albumLanded, artistLanded, trackLanded } from './edit-landed';
import { optimisticEdit, serializeRefetch } from './optimistic-edit';

const refetchAlbums = serializeRefetch(() => albumReads.during(albumCollection.utils.refetch));
const refetchArtists = serializeRefetch(() => artistReads.during(artistCollection.utils.refetch));
const refetchGenres = serializeRefetch(() => genreReads.during(genreCollection.utils.refetch));
const refetchTracks = serializeRefetch(() => trackReads.during(trackCollection.utils.refetch));

// Only what the server will plainly store is applied ahead; derived values (album type, new album,
// new genre) wait for the server.

export function editAlbums(ids: string[], set: AlbumEdit): Promise<unknown> {
  return optimisticEdit({
    apply: () =>
      albumCollection.update(ids, (drafts) => {
        for (const album of drafts) {
          if (set.name !== undefined) {
            album.name = set.name;
          }
          if (set.artists !== undefined) {
            album.artists = set.artists;
          }
          // The server stores a cleared year as 0.
          if (set.year !== undefined) {
            album.year = set.year ?? 0;
          }
          if (set.type !== undefined) {
            album.typeLocked = set.type !== '';
            if (set.type !== '') {
              album.type = set.type;
            }
          }
        }
      }),
    request: () => albumsClient.updateMany(ids, set),
    synced: [{ service: pb.collection('albums'), ids, refetch: refetchAlbums, landed: albumLanded(set) }],
  });
}

export function editArtist(id: string, set: ArtistEdit): Promise<unknown> {
  return optimisticEdit({
    apply: () =>
      artistCollection.update(id, (artist) => {
        if (set.name !== undefined) {
          artist.name = set.name;
        }
        if (set.bio !== undefined) {
          artist.bio = set.bio;
        }
      }),
    request: () => artistsClient.update(id, set),
    synced: [{ service: pb.collection('artists'), ids: [id], refetch: refetchArtists, landed: artistLanded(set) }],
  });
}

export async function editTracks(ids: string[], set: TrackEdit, genres: Map<string, Genre>): Promise<TrackEditResult> {
  const genreIds = set.genres === undefined ? undefined : knownGenres(set.genres, genres);
  let movedTo: string | undefined;
  const result = await optimisticEdit({
    apply: () =>
      trackCollection.update(ids, (drafts) => {
        for (const track of drafts) {
          if (set.title !== undefined) {
            track.title = set.title;
          }
          if (set.artists !== undefined) {
            track.artists = set.artists;
          }
          if (set.album !== undefined && 'albumId' in set.album) {
            track.album = set.album.albumId;
          }
          if (genreIds !== undefined) {
            track.genres = genreIds;
          }
          if (set.trackNumber !== undefined || set.discNumber !== undefined || set.year !== undefined) {
            const metadata = { ...track.metadata };
            for (const key of ['trackNumber', 'discNumber', 'year'] as const) {
              const value = set[key];
              if (value === null) {
                delete metadata[key];
              } else if (value !== undefined) {
                metadata[key] = value;
              }
            }
            track.metadata = metadata;
          }
        }
      }),
    request: async () => {
      const result = await tracksClient.update(ids, set);
      movedTo = result.albumId;
      return result;
    },
    synced: [{ service: pb.collection('tracks'), ids, refetch: refetchTracks, landed: trackLanded(set, genreIds, () => movedTo) }],
  });
  // The server creates or deletes the albums and genres the caller goes on to use: read them back now; realtime covers a failure.
  const reconciling: Promise<void>[] = [];
  if (set.album !== undefined) {
    reconciling.push(refetchAlbums());
  }
  if (set.genres !== undefined && genreIds === undefined) {
    reconciling.push(refetchGenres());
  }
  await Promise.allSettled(reconciling);
  return result;
}

/** Genre ids by name, or undefined when one does not exist yet (the server creates it). */
function knownGenres(names: string[], genres: Map<string, Genre>): string[] | undefined {
  const byName = new Map(Array.from(genres.values(), (genre) => [genre.name, genre.id]));
  const ids = names.map((name) => byName.get(name.trim()));
  return ids.every((id) => id !== undefined) ? ids : undefined;
}
