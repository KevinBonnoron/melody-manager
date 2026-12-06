import { BasicIndex, createCollection } from '@tanstack/react-db';
import { pocketbaseCollectionOptions } from 'pocketbase-db-collection';
import { deadlineReads } from '@/lib/deadline-fetch';
import { pb } from '@/lib/pocketbase';
import type { Album } from '@/shared';

const recordService = pb.collection<Album>('albums');
export const albumReads = deadlineReads();
export const albumCollection = createCollection(
  pocketbaseCollectionOptions({
    recordService,
    options: { fetch: albumReads.fetch },
  }),
);

albumCollection.createIndex((row) => row.id, { indexType: BasicIndex });
