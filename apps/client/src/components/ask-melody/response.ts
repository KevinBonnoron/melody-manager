import { z } from 'zod';

const name = z.string().trim().min(1).max(200);
export const textProps = z.strictObject({ text: z.string().trim().min(1).max(2000) });
const results = z.array(z.strictObject({ id: z.string().min(1).optional(), name: z.string() })).max(6);
const suggestions = z.strictObject({ names: z.array(name).min(1).max(6), results });
export const artistProps = z.union([suggestions, z.strictObject({ query: name, results })]);
export const trackProps = z.strictObject({ query: name.optional(), artist: name.optional(), results }).refine(({ query, artist }) => !!query || !!artist);
export const albumProps = z.union([suggestions, trackProps]);
export type MusicResult = z.infer<typeof results>[number];

const block = z.discriminatedUnion('type', [z.strictObject({ type: z.literal('Text'), props: textProps }), z.strictObject({ type: z.literal('Artists'), props: artistProps }), z.strictObject({ type: z.literal('Albums'), props: albumProps }), z.strictObject({ type: z.literal('Tracks'), props: trackProps })]);
export const answer = z.strictObject({ blocks: z.array(block).min(1).max(4) });
export type Answer = z.infer<typeof answer>;
