import type { RecordModel } from 'pocketbase';
import type { AlbumEdit } from '@/clients/albums.client';
import type { ArtistEdit } from '@/clients/artists.client';
import type { TrackEdit } from '@/clients/tracks.client';
import { sameList, sameSet } from './field-values';

// Each predicate says whether a realtime record already holds the values an edit submitted. Values the
// server derives (new genre) cannot be compared, so such an edit never lands here and the refetch
// fallback confirms it. A new album is compared once the response has named it.

export const albumLanded =
  (set: AlbumEdit) =>
  (record: RecordModel): boolean =>
    (set.name === undefined || record.name === set.name) &&
    (set.artists === undefined || sameList(record.artists ?? [], set.artists)) &&
    (set.year === undefined || (record.year ?? 0) === (set.year ?? 0)) &&
    (set.type === undefined || (set.type === '' ? !record.typeLocked : record.typeLocked === true && record.type === set.type));

export const artistLanded =
  (set: ArtistEdit) =>
  (record: RecordModel): boolean =>
    (set.name === undefined || record.name === set.name) && (set.bio === undefined || (record.bio ?? '') === set.bio);

export const trackLanded =
  (set: TrackEdit, genreIds: readonly string[] | undefined, newAlbumId: () => string | undefined = () => undefined) =>
  (record: RecordModel): boolean => {
    const metadata = record.metadata ?? {};
    const albumId = set.album === undefined ? undefined : 'albumId' in set.album ? set.album.albumId : newAlbumId();
    return (
      (set.title === undefined || record.title === set.title) &&
      (set.artists === undefined || sameList(record.artists ?? [], set.artists)) &&
      (set.album === undefined || (albumId !== undefined && record.album === albumId)) &&
      (set.genres === undefined || (genreIds !== undefined && sameSet(record.genres ?? [], genreIds))) &&
      (['trackNumber', 'discNumber', 'year'] as const).every((key) => {
        const value = set[key];
        return value === undefined || (value === null ? metadata[key] == null : metadata[key] === value);
      })
    );
  };
