import { BasicIndex, createCollection } from '@tanstack/react-db';
import { pocketbaseCollectionOptions } from 'pocketbase-db-collection';
import { deadlineReads } from '@/lib/deadline-fetch';
import { pb } from '@/lib/pocketbase';
import type { Genre } from '@/shared';

const recordService = pb.collection<Genre>('genres');
export const genreReads = deadlineReads();
export const genreCollection = createCollection(
  pocketbaseCollectionOptions({
    recordService,
    options: { fetch: genreReads.fetch },
  }),
);

genreCollection.createIndex((row) => row.id, { indexType: BasicIndex });
