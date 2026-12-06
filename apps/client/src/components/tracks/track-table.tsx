import { type ColumnDef, columnSizingFeature, FlexRender, metaHelper, type Row, tableFeatures, useTable } from '@tanstack/react-table';
import { Clock, Headphones } from 'lucide-react';
import { memo, useCallback, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Skeleton } from '@/components/ui/skeleton';
import { TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { useAuthUser } from '@/hooks/use-auth-user';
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
import { inSelectionMode, SelectionScope, selection, useIsSelected } from '../editor/selection';
import { TrackSelectAllHeader, TrackSelectCell } from '../editor/track-select-cells';
import { useLongPressSelect } from '../editor/use-long-press-select';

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
  const isAdmin = useAuthUser().role === 'admin';
  const trackIds = useMemo(() => tracks.map((track) => track.id), [tracks]);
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
      ...(isAdmin
        ? [
            {
              id: 'select',
              header: () => <TrackSelectAllHeader ids={trackIds} />,
              cell: ({ row }) => <TrackSelectCell track={row.original} />,
              meta: {
                className: 'hidden justify-end px-0 [[data-select-mode]_&]:flex pointer-fine:[[data-can-select]_&]:flex [&>[role=checkbox]]:translate-y-0',
              },
              size: 36,
            } satisfies ColumnDef<typeof features, Track>,
          ]
        : []),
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
    [queueableTracks, t, getPlayCount, isAdmin, trackIds],
  );

  const table = useTable({
    features,
    data: tracks,
    columns,
  });

  const { rows } = table.getRowModel();

  return (
    <SelectionScope kind="track" order={trackIds}>
      <div className="border rounded-lg overflow-hidden">
        <table className="grid w-full text-sm">
          <TableHeader className="sticky top-0 bg-background z-10 border-b grid">
            {table.getHeaderGroups().map((headerGroup) => (
              <TableRow key={headerGroup.id} className="group flex w-full items-center">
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
            {rows.map((row) => (
              <TrackRow key={row.id} row={row} current={nowPlaying?.id === row.original.id && isPlaying} disliked={isDisliked(row.original.id)} playCount={getPlayCount(row.original.id)} unavailableLabel={t('Track.unavailable')} order={trackIds} onPlay={handleTrackClick} />
            ))}
          </TableBody>
        </table>
      </div>
    </SelectionScope>
  );
}

interface TrackRowProps {
  row: Row<typeof features, Track>;
  current: boolean;
  disliked: boolean;
  unavailableLabel: string;
  order: readonly string[];
  /** Not read by the row: it makes the memo re-render when the count shown by the play-count cell changes. */
  playCount: number;
  onPlay: (track: Track) => void;
}

const TrackRow = memo(function TrackRow({ row, current, disliked, unavailableLabel, order, onPlay }: TrackRowProps) {
  const track = row.original;
  const selected = useIsSelected('track', track.id);
  const { swallowClick, ...longPress } = useLongPressSelect('track', track.id);
  const unplayable = track.availability === 'none';
  return (
    <TableRow
      title={unplayable ? unavailableLabel : undefined}
      className={cn(
        'flex w-full items-center group pointer-coarse:select-none [-webkit-touch-callout:none] [content-visibility:auto] [contain-intrinsic-size:auto_49px]',
        unplayable ? 'opacity-40 saturate-0 cursor-not-allowed' : disliked ? 'opacity-40 cursor-default' : 'cursor-pointer',
        current && 'bg-primary/5',
        selected && 'bg-primary/10',
      )}
      data-selected={selected || undefined}
      {...longPress}
      onMouseDown={(e) => {
        // A shift-click selects a range: it must not also select the text between the rows.
        if (e.shiftKey && inSelectionMode()) {
          e.preventDefault();
        }
      }}
      onClick={(e) => {
        if (swallowClick(e)) {
          return;
        }
        const target = e.target as HTMLElement;
        if (!e.currentTarget.contains(target)) {
          return;
        }
        if (target.closest('button, a, input, select, textarea, [role="button"]')) {
          return;
        }
        if (inSelectionMode()) {
          selection.pick('track', track.id, order, e.shiftKey);
          return;
        }

        onPlay(track);
      }}
    >
      {row.getAllCells().map((cell) => {
        const isGrow = cell.column.columnDef.meta?.grow;
        const style = isGrow ? { flex: '1 1 0%', minWidth: 0 } : { width: cell.column.getSize(), flex: 'none' };
        return (
          <TableCell key={cell.id} className={cn('flex items-center', cell.column.columnDef.meta?.className)} style={style}>
            <FlexRender cell={cell} />
          </TableCell>
        );
      })}
    </TableRow>
  );
});

const skeletonColumns = [
  { width: 36, className: 'hidden pointer-fine:[[data-can-select]_&]:flex', bar: '' },
  { width: 48, className: 'flex justify-center', bar: 'w-3' },
  { width: 0, className: 'flex', bar: 'w-40' },
  { width: 200, className: 'hidden lg:flex', bar: 'w-24' },
  { width: 96, className: 'flex justify-center', bar: 'w-9' },
  { width: 72, className: 'hidden sm:flex justify-center', bar: 'w-4' },
  { width: 128, className: 'flex justify-center', bar: 'w-12' },
];

/** Placeholder with the columns and row heights of `TrackTable`. */
export function TrackTableSkeleton({ rows = 8 }: { rows?: number }) {
  const line = (key: string, height: string) => (
    <div key={key} className={cn('flex w-full items-center border-b last:border-b-0', height)}>
      {skeletonColumns.map((column) => (
        <div key={column.width + column.bar} className={cn('items-center px-2', column.className)} style={column.width ? { width: column.width, flex: 'none' } : { flex: '1 1 0%', minWidth: 0 }}>
          {column.bar && <Skeleton className={cn('h-3.5', column.bar)} />}
        </div>
      ))}
    </div>
  );
  return (
    <div className="border rounded-lg overflow-hidden">
      {line('header', 'h-[42px]')}
      {Array.from({ length: rows }, (_, i) => line(`row-${i}`, 'h-[49px]'))}
    </div>
  );
}
