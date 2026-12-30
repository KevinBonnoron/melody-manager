import { Link } from '@tanstack/react-router';
import { User } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MediaCard } from '@/components/library/media-card';
import { SelectableCard } from '@/components/library/selectable-card';
import { useAlbumsForArtist } from '@/hooks/use-album';
import { getArtistCoverUrl } from '@/lib/cover-url';
import { useTheme } from '@/providers/ThemeProvider';
import type { Artist } from '@/shared';

interface Props {
  artist: Artist;
  albumIds?: Set<string> | null;
}

export function ArtistCard({ artist, albumIds }: Props) {
  const { skin, showMetadata } = useTheme();
  const imageUrl = getArtistCoverUrl(artist);
  return (
    <SelectableCard kind="artist" id={artist.id} name={artist.name}>
      <Link to="/artists/$artistId" params={{ artistId: artist.id }} className="block">
        <MediaCard kind="artist" skin={skin} artwork={imageUrl ? <img src={imageUrl} alt="" /> : <User />} title={artist.name} details={showMetadata && <AlbumCount artist={artist} albumIds={albumIds} />} />
      </Link>
    </SelectableCard>
  );
}

function AlbumCount({ artist, albumIds }: Props) {
  const { t } = useTranslation();
  const { data: albums = [] } = useAlbumsForArtist(artist.id);
  const count = albumIds ? albums.reduce((total, album) => total + Number(albumIds.has(album.id)), 0) : albums.length;
  return (
    <span className="truncate">
      {count} {t('ArtistPage.albums', { count })}
    </span>
  );
}
