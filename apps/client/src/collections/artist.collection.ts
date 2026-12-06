import { BasicIndex, createCollection } from '@tanstack/react-db';
import { pocketbaseCollectionOptions } from 'pocketbase-db-collection';
import { deadlineReads } from '@/lib/deadline-fetch';
import { pb } from '@/lib/pocketbase';
import type { Artist } from '@/shared';

const recordService = pb.collection<Artist>('artists');
export const artistReads = deadlineReads();
export const artistCollection = createCollection(
  pocketbaseCollectionOptions({
    recordService,
    options: { fetch: artistReads.fetch },
  }),
);

artistCollection.createIndex((row) => row.id, { indexType: BasicIndex });
