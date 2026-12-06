import { Link } from '@tanstack/react-router';
import { User } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useAlbumsForArtist } from '@/hooks/use-album';
import { getArtistCoverUrl } from '@/lib/cover-url';
import type { Artist } from '@/shared';
import { SelectBox, SelectRing } from '../editor/select-mark';
import { inSelectionMode, selection, useSelectionOrder } from '../editor/selection';
import { useLongPressSelect } from '../editor/use-long-press-select';

interface Props {
  artist: Artist;
  albumIds?: Set<string> | null;
}

export function ArtistCard({ artist, albumIds }: Props) {
  const { t } = useTranslation();
  const { data: albums = [] } = useAlbumsForArtist(artist.id);
  const albumCount = albumIds ? albums.filter((album) => albumIds.has(album.id)).length : albums.length;
  const imageUrl = getArtistCoverUrl(artist);
  const selectionOrder = useSelectionOrder();
  const { swallowClick, ...longPress } = useLongPressSelect('artist', artist.id);
  return (
    <div
      className="group relative pointer-coarse:select-none [-webkit-touch-callout:none]"
      {...longPress}
      onClickCapture={(event) => {
        if (swallowClick(event)) {
          return;
        }
        if (inSelectionMode()) {
          event.preventDefault();
          event.stopPropagation();
          selection.pick('artist', artist.id, selectionOrder, event.shiftKey);
        }
      }}
    >
      <Link to="/artists/$artistId" params={{ artistId: artist.id }} className="flex flex-col items-center gap-1.5 sm:gap-2 cursor-pointer">
        <div className="relative aspect-square w-full overflow-hidden rounded-full bg-gradient-to-br from-primary/20 to-accent/20 flex items-center justify-center">
          {/* Zooms inside the circle: content-visibility clips anything outside the grid cell, selection ring included. */}
          {imageUrl ? <img src={imageUrl} alt={artist.name} className="h-full w-full object-cover transition-transform duration-300 group-hover:scale-105" /> : <User className="h-1/3 w-1/3 text-primary/60 transition-transform duration-300 group-hover:scale-105" />}
          <SelectRing kind="artist" id={artist.id} className="ring-0 shadow-[inset_0_0_0_3px_var(--color-primary),inset_0_0_0_6px_var(--color-background)]" />
        </div>
        <div className="flex flex-col items-center gap-0 text-center w-full px-1">
          <h3 className="font-semibold text-xs sm:text-sm line-clamp-1">{artist.name}</h3>
          <p className="hidden sm:block text-[11px] text-muted-foreground">
            {albumCount} {t('ArtistPage.albums', { count: albumCount })}
          </p>
        </div>
      </Link>
      {/* A vertical margin in % is a share of the width, which places the box on the circle above the name. */}
      <SelectBox kind="artist" id={artist.id} label={t('Selection.select', { name: artist.name })} className="absolute top-0 left-[8%] mt-[8%] size-5" />
    </div>
  );
}
