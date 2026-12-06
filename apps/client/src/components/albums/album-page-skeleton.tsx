import { PageHeaderSkeleton } from '../layout/page-header-block';
import { TrackTableSkeleton } from '../tracks/track-table';

export function AlbumPageSkeleton() {
  return (
    <>
      <PageHeaderSkeleton />
      <TrackTableSkeleton />
    </>
  );
}
