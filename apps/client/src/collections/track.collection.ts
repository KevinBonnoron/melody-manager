import { BasicIndex, createCollection } from '@tanstack/react-db';
import { pocketbaseCollectionOptions } from 'pocketbase-db-collection';
import { deadlineReads } from '@/lib/deadline-fetch';
import { pb } from '@/lib/pocketbase';
import type { Track } from '@/shared';

const recordService = pb.collection<Track>('tracks');
export const trackReads = deadlineReads();
export const trackCollection = createCollection(
  pocketbaseCollectionOptions({
    recordService,
    options: { fetch: trackReads.fetch },
  }),
);

trackCollection.createIndex((row) => row.id, { indexType: BasicIndex });
trackCollection.createIndex((row) => row.album, { indexType: BasicIndex });
trackCollection.createIndex((row) => row.source, { indexType: BasicIndex });
