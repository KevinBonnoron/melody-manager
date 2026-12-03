import { useLiveQuery } from '@tanstack/react-db';
import { useMemo } from 'react';
import { albumCollection } from '@/collections/album.collection';
import { artistCollection } from '@/collections/artist.collection';
import { genreCollection } from '@/collections/genre.collection';
import { trackCollection } from '@/collections/track.collection';
import { getAlbumCoverUrl, getArtistCoverUrl } from '@/lib/cover-url';
import type { Album, Artist, Genre, Track } from '@/shared';

export interface EncoreLibrary {
  ready: boolean;
  track: (id: string) => Track | undefined;
  album: (id: string) => Album | undefined;
  artist: (id: string) => Artist | undefined;
  genre: (id: string) => Genre | undefined;
  artistNames: (track: Track) => string;
  albumArtists: (album: Album) => string;
  trackCover: (track: Track) => string | undefined;
  albumCover: (id: string) => string | undefined;
  artistCover: (id: string) => string | undefined;
}

export function useEncoreLibrary(): EncoreLibrary {
  const { data: tracks = [], isLoading: tracksLoading } = useLiveQuery({ query: (q) => q.from({ tracks: trackCollection }) });
  const { data: albums = [], isLoading: albumsLoading } = useLiveQuery({ query: (q) => q.from({ albums: albumCollection }) });
  const { data: artists = [], isLoading: artistsLoading } = useLiveQuery({ query: (q) => q.from({ artists: artistCollection }) });
  const { data: genres = [], isLoading: genresLoading } = useLiveQuery({ query: (q) => q.from({ genres: genreCollection }) });
  const ready = !tracksLoading && !albumsLoading && !artistsLoading && !genresLoading;

  return useMemo(() => {
    const trackMap = new Map(tracks.map((track) => [track.id, track as Track]));
    const albumMap = new Map(albums.map((album) => [album.id, album as Album]));
    const artistMap = new Map(artists.map((artist) => [artist.id, artist as Artist]));
    const genreMap = new Map(genres.map((genre) => [genre.id, genre as Genre]));
    const names = (ids: string[]) =>
      ids
        .map((id) => artistMap.get(id)?.name)
        .filter(Boolean)
        .join(', ');
    const albumCover = (id: string) => {
      const album = albumMap.get(id);
      return album ? getAlbumCoverUrl(album) : undefined;
    };

    return {
      ready,
      track: (id) => trackMap.get(id),
      album: (id) => albumMap.get(id),
      artist: (id) => artistMap.get(id),
      genre: (id) => genreMap.get(id),
      artistNames: (track) => names(track.artists),
      albumArtists: (album) => names(album.artists),
      trackCover: (track) => albumCover(track.album) ?? track.metadata?.coverArtUrl,
      albumCover,
      artistCover: (id) => {
        const artist = artistMap.get(id);
        return artist ? getArtistCoverUrl(artist) : undefined;
      },
    };
  }, [ready, tracks, albums, artists, genres]);
}
