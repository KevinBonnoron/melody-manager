import { type ColumnDef, columnSizingFeature, metaHelper, tableFeatures, useTable } from '@tanstack/react-table';
import { Clock, Headphones } from 'lucide-react';
import { useCallback, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { useTrackRatings } from '@/hooks/use-ratings';
import { useTrackPlays } from '@/hooks/use-track-plays';
import { fromTrack } from '@/lib/from-track';
import { cn } from '@/lib/utils';
import type { Track } from '@/shared';
import { TrackActionsCell } from '../albums/table/track-actions-cell';
import { TrackArtistsCell } from '../albums/table/track-artists-cell';
import { TrackDurationCell } from '../albums/table/track-duration-cell';
import { TrackIndexButton } from '../albums/table/track-index-button';
import { TrackTitleCell } from '../albums/table/track-title-cell';

const features = tableFeatures({
  columnSizingFeature,
  columnMeta: metaHelper<{
    className?: string;
    grow?: boolean;
  }>(),
});

interface Props {
  tracks: Track[];
}

export function TrackTable({ tracks }: Props) {
  const { t } = useTranslation();
  const { play, togglePlayPause, currentTrack } = useMusicPlayer();
  const { track: nowPlaying, isPlaying } = useNowPlaying();
  const { isDisliked } = useTrackRatings();
  const { getPlayCount } = useTrackPlays();
  const currentTrackId = currentTrack?.id;
  const queueableTracks = useMemo(() => tracks.filter((track) => !isDisliked(track.id) && track.availability !== 'none'), [tracks, isDisliked]);
  const handleTrackClick = useCallback(
    (track: Track) => {
      if (isDisliked(track.id) || track.availability === 'none') {
        return;
      }

      if (currentTrackId === track.id) {
        togglePlayPause();
      } else {
        play(fromTrack(track, queueableTracks));
      }
    },
    [currentTrackId, togglePlayPause, queueableTracks, play, isDisliked],
  );

  const columns = useMemo<Array<ColumnDef<typeof features, Track>>>(
    () => [
      {
        id: 'index',
        header: () => '#',
        cell: ({ row }) => <TrackIndexButton index={row.index + 1} track={row.original} contextTracks={queueableTracks} />,
        meta: {
          className: 'justify-center',
        },
        size: 48,
      },
      {
        accessorKey: 'title',
        header: t('AlbumTable.title'),
        cell: ({ row }) => <TrackTitleCell track={row.original} />,
        meta: {
          grow: true,
        },
      },
      {
        id: 'artists',
        header: t('AlbumTable.artist'),
        cell: ({ row }) => <TrackArtistsCell track={row.original} />,
        meta: {
          className: 'hidden lg:flex',
        },
        size: 200,
      },
      {
        accessorKey: 'duration',
        header: () => (
          <>
            <Clock className="h-4 w-4" aria-hidden="true" />
            <span className="sr-only">{t('AlbumTable.duration')}</span>
          </>
        ),
        cell: ({ row }) => <TrackDurationCell track={row.original} />,
        meta: {
          className: 'justify-center',
        },
        size: 96,
      },
      {
        id: 'playCount',
        header: () => (
          <>
            <Headphones className="h-4 w-4" aria-hidden="true" />
            <span className="sr-only">{t('AlbumTable.playCount')}</span>
          </>
        ),
        cell: ({ row }) => {
          const count = getPlayCount(row.original.id);
          return <span className="text-muted-foreground text-sm">{count > 0 ? count : ''}</span>;
        },
        meta: {
          className: 'justify-center hidden sm:flex',
        },
        size: 72,
      },
      {
        id: 'actions',
        header: () => t('AlbumTable.actions'),
        cell: ({ row }) => <TrackActionsCell track={row.original} />,
        meta: {
          className: 'justify-center',
        },
        size: 128,
      },
    ],
    [queueableTracks, t, getPlayCount],
  );

  const table = useTable({
    features,
    data: tracks,
    columns,
  });

  const { rows } = table.getRowModel();

  return (
    <div className="border rounded-lg overflow-hidden">
      <table className="grid w-full text-sm">
        <TableHeader className="sticky top-0 bg-background z-10 border-b grid">
          {table.getHeaderGroups().map((headerGroup) => (
            <TableRow key={headerGroup.id} className="flex w-full items-center">
              {headerGroup.headers.map((header) => {
                const isGrow = header.column.columnDef.meta?.grow;
                const style = isGrow ? { flex: '1 1 0%', minWidth: 0 } : { width: header.column.getSize(), flex: 'none' };
                return (
                  <TableHead key={header.id} className={cn('flex items-center', header.column.columnDef.meta?.className)} style={style}>
                    {header.isPlaceholder ? null : <table.FlexRender header={header} />}
                  </TableHead>
                );
              })}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody className="grid">
          {rows.map((row) => {
            const track = row.original;
            const isCurrentTrack = nowPlaying?.id === track.id && isPlaying;
            const isTrackDisliked = isDisliked(track.id);
            const unplayable = track.availability === 'none';
            return (
              <TableRow
                key={row.id}
                title={unplayable ? t('Track.unavailable') : undefined}
                className={`flex w-full items-center group ${unplayable ? 'opacity-40 saturate-0 cursor-not-allowed' : isTrackDisliked ? 'opacity-40 cursor-default' : 'cursor-pointer'} ${isCurrentTrack ? 'bg-primary/5' : ''}`}
                onClick={(e) => {
                  const target = e.target as HTMLElement;
                  if (!e.currentTarget.contains(target)) {
                    return;
                  }
                  if (target.closest('button, a, input, select, textarea, [role="button"]')) {
                    return;
                  }

                  handleTrackClick(track);
                }}
              >
                {row.getAllCells().map((cell) => {
                  const isGrow = cell.column.columnDef.meta?.grow;
                  const style = isGrow ? { flex: '1 1 0%', minWidth: 0 } : { width: cell.column.getSize(), flex: 'none' };
                  return (
                    <TableCell key={cell.id} className={cn('flex items-center', cell.column.columnDef.meta?.className)} style={style}>
                      <table.FlexRender cell={cell} />
                    </TableCell>
                  );
                })}
              </TableRow>
            );
          })}
        </TableBody>
      </table>
    </div>
  );
}
