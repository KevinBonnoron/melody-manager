import { z } from 'zod';
import { accents, modes, skins } from '@/lib/preferences';
import type { SearchResult } from '@/shared';
import { appActionProps } from './app-action';
import { libraryActionProps } from './library-action';

const name = z.string().trim().min(1).max(200);
const names = z.array(name).min(1).max(12).optional();
const year = z.int().min(1000).max(2999).optional();
const trackIds = z.array(z.string().min(1)).max(100);

const selection = {
  artists: names,
  genres: names,
  album: name.optional(),
  track: name.optional(),
  fromYear: year,
  toYear: year,
  liked: z.boolean().optional(),
  limit: z.int().min(1).max(100).optional(),
  minutes: z.int().min(1).max(480).optional(),
  order: z.enum(['shuffle', 'recent', 'popular', 'leastPlayed', 'forgotten']).optional(),
};

export const playlistProps = z
  .strictObject({
    ...selection,
    title: name,
    trackIds,
    fallbackTrackIds: trackIds.optional(),
  })
  .refine(({ trackIds, fallbackTrackIds }) => !trackIds.length || !fallbackTrackIds);
export type PlaylistProps = z.infer<typeof playlistProps>;

export const textProps = z.strictObject({ text: z.string().trim().min(1).max(2000) });
const musicResult = z.strictObject({ id: z.string().min(1).optional(), name: z.string(), plays: z.int().positive().optional() });
const results = z.array(musicResult).max(6);
const suggestions = z.strictObject({ names: z.array(name).min(1).max(6), results });
export const artistProps = z.union([suggestions, z.strictObject({ query: name, results })]);
export const albumProps = z.union([suggestions, z.strictObject({ query: name.optional(), artist: name.optional(), results }).refine(({ query, artist }) => !!query || !!artist)]);
export const trackProps = z.strictObject({ ...selection, albumOnly: z.boolean().optional(), tied: z.int().min(2).optional(), results: z.array(musicResult).max(100) });
export type MusicResult = z.infer<typeof musicResult>;

export const externalSearchProps = z.strictObject({
  query: name,
  kind: z.enum(['track', 'album', 'artist', 'playlist']).optional(),
  source: name.optional(),
  results: z.array(z.custom<SearchResult>()).optional(),
  error: z.enum(['unavailable', 'error']).optional(),
});
export type ExternalSearchProps = z.infer<typeof externalSearchProps>;

const categories = ['artists', 'genres', 'albums', 'tracks'] as const;
const ranking = z.strictObject({
  category: z.enum(categories),
  entries: z.array(z.strictObject({ id: z.string(), name: z.string(), detail: z.string().optional(), count: z.int().positive() })).max(5),
});
export const statsProps = z.strictObject({
  focus: z.enum(['overview', ...categories]).optional(),
  summary: z.strictObject({
    totalPlays: z.int().nonnegative(),
    totalSeconds: z.int().nonnegative(),
    uniqueTracks: z.int().nonnegative(),
    uniqueArtists: z.int().nonnegative(),
    playsPerTrack: z.number().nonnegative(),
    rankings: z.array(ranking).max(2),
  }),
});
export type StatsProps = z.infer<typeof statsProps>;
export const themeProps = z.strictObject({ theme: z.enum(skins).optional(), mode: z.enum(modes).optional(), accent: z.enum(accents).optional() });
export const playerProps = z.discriminatedUnion('action', [
  z.strictObject({ action: z.enum(['like', 'dislike', 'clearRating', 'pause', 'resume', 'next', 'previous', 'seekForward', 'seekBackward', 'repeatOne', 'repeatAll', 'repeatOff', 'shuffleOn', 'shuffleOff', 'clearQueue', 'mute', 'unmute', 'queue', 'devices', 'audioFormat']) }),
  z.strictObject({ action: z.literal('volume'), value: z.int().min(0).max(100) }),
  z.strictObject({ action: z.literal('seekTo'), value: z.int().min(0).max(86400) }),
]);
export type PlayerProps = z.infer<typeof playerProps>;

const block = z.discriminatedUnion('type', [
  z.strictObject({ type: z.literal('Text'), props: textProps }),
  z.strictObject({ type: z.literal('Artists'), props: artistProps }),
  z.strictObject({ type: z.literal('Albums'), props: albumProps }),
  z.strictObject({ type: z.literal('Tracks'), props: trackProps }),
  z.strictObject({ type: z.literal('ExternalSearch'), props: externalSearchProps }),
  z.strictObject({ type: z.literal('Stats'), props: statsProps }),
  z.strictObject({ type: z.literal('Theme'), props: themeProps }),
  z.strictObject({ type: z.literal('Player'), props: playerProps }),
  z.strictObject({ type: z.literal('LibraryAction'), props: libraryActionProps }),
  z.strictObject({ type: z.literal('AppAction'), props: appActionProps }),
  z.strictObject({ type: z.literal('Playlist'), props: playlistProps }),
]);
export const answer = z.strictObject({ blocks: z.array(block).min(1).max(4) });
export type Answer = z.infer<typeof answer>;
