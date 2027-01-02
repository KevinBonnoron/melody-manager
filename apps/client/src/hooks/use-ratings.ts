import { and, eq, useLiveQuery } from '@tanstack/react-db';
import { useCallback, useMemo } from 'react';
import { albumCollection } from '@/collections/album.collection';
import { artistCollection } from '@/collections/artist.collection';
import { albumRatingCollection, artistRatingCollection, playlistRatingCollection, trackRatingCollection } from '@/collections/rating.collection';
import { trackCollection } from '@/collections/track.collection';
import type { RatingValue, Track } from '@/shared';
import { useAuthUser } from './use-auth-user';

type RatingCollection = typeof trackRatingCollection;
type Rating = { id: string; user: string; value: RatingValue } & Record<string, unknown>;

const collections = {
  track: trackRatingCollection,
  album: albumRatingCollection,
  artist: artistRatingCollection,
  playlist: playlistRatingCollection,
};

export function useRatings(field: keyof typeof collections) {
  const collection = collections[field] as RatingCollection;
  const user = useAuthUser();
  const { data = [], isReady, isError } = useLiveQuery({ query: (q) => q.from({ ratings: collection }).where(({ ratings }) => eq(ratings.user, user.id)) });
  const ratings = data as unknown as Rating[];

  const ratingOf = useCallback((id: string) => ratings.find((rating) => rating[field] === id), [ratings, field]);
  const isLiked = useCallback((id: string) => ratingOf(id)?.value === 'like', [ratingOf]);
  const isDisliked = useCallback((id: string) => ratingOf(id)?.value === 'dislike', [ratingOf]);

  const rate = useCallback(
    (id: string, value: RatingValue | null, toggle = false) => {
      const current = ratingOf(id);
      if (value === null || (toggle && current?.value === value)) {
        return current && collection.delete(current.id);
      }
      if (!current) {
        return collection.insert({ id: collection.utils.newId(), user: user.id, [field]: id, value } as never);
      }
      if (current.value !== value) {
        return collection.update(current.id, (draft: { value: RatingValue }) => {
          draft.value = value;
        });
      }
    },
    [collection, field, ratingOf, user.id],
  );

  const toggleLike = useCallback((id: string) => rate(id, 'like', true), [rate]);
  const toggleDislike = useCallback((id: string) => rate(id, 'dislike', true), [rate]);

  const likedIds = useMemo(() => ratings.filter((rating) => rating.value === 'like').map((rating) => rating[field] as string), [ratings, field]);

  return { ratings, ratingOf, isLiked, isDisliked, rate, toggleLike, toggleDislike, likedIds, isReady, isError };
}

export const useTrackRatings = () => useRatings('track');
export const useAlbumRatings = () => useRatings('album');
export const useArtistRatings = () => useRatings('artist');
export const usePlaylistRatings = () => useRatings('playlist');

export function useLikedTracks() {
  const user = useAuthUser();
  const { data = [] } = useLiveQuery({
    query: (q) =>
      q
        .from({ ratings: trackRatingCollection })
        .where(({ ratings }) => and(eq(ratings.user, user.id), eq(ratings.value, 'like')))
        .innerJoin({ track: trackCollection }, ({ ratings, track }) => eq(ratings.track, track.id))
        .select(({ track }) => ({ ...track })),
  });

  return { data: data as unknown as Track[] };
}

export function useLikedAlbumIds() {
  const user = useAuthUser();
  const { data = [] } = useLiveQuery({
    query: (q) =>
      q
        .from({ ratings: albumRatingCollection })
        .where(({ ratings }) => and(eq(ratings.user, user.id), eq(ratings.value, 'like')))
        .innerJoin({ album: albumCollection }, ({ ratings, album }) => eq(ratings.album, album.id))
        .select(({ album }) => ({ id: album.id })),
  });
  const ids = useMemo(() => data.map((row) => row.id as string), [data]);
  return { data: ids };
}

export function useLikedArtistIds() {
  const user = useAuthUser();
  const { data = [] } = useLiveQuery({
    query: (q) =>
      q
        .from({ ratings: artistRatingCollection })
        .where(({ ratings }) => and(eq(ratings.user, user.id), eq(ratings.value, 'like')))
        .innerJoin({ artist: artistCollection }, ({ ratings, artist }) => eq(ratings.artist, artist.id))
        .select(({ artist }) => ({ id: artist.id })),
  });
  const ids = useMemo(() => data.map((row) => row.id as string), [data]);
  return { data: ids };
}
