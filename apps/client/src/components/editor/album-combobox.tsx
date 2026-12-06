import { ChevronsUpDown, Disc3 } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import type { TrackEdit } from '@/clients/tracks.client';
import { Button } from '@/components/ui/button';
import { artistNames, useAlbumsById, useArtistsById } from '@/hooks/use-library-index';
import { cn } from '@/lib/utils';
import { PickerPopover } from './picker-popover';

export type AlbumChoice = NonNullable<TrackEdit['album']>;

interface Props {
  id?: string;
  value: AlbumChoice | undefined;
  onChange: (choice: AlbumChoice) => void;
  mixed?: boolean;
  preferArtistIds?: readonly string[];
}

export function AlbumCombobox({ id, value, onChange, mixed, preferArtistIds = [] }: Props) {
  const { t } = useTranslation();
  const albumsById = useAlbumsById();
  const artistsById = useArtistsById();
  const options = useMemo(() => {
    const preferred = (artists: string[]) => (artists.some((id) => preferArtistIds.includes(id)) ? 0 : 1);
    return [...albumsById.values()].sort((a, b) => preferred(a.artists) - preferred(b.artists) || a.name.localeCompare(b.name)).map((album) => ({ id: album.id, label: album.name, hint: artistNames(album.artists, artistsById), icon: <Disc3 /> }));
  }, [albumsById, artistsById, preferArtistIds]);
  // An album is identified by its name and first artist: only the new album's principal artist reserves a name.
  const reserved = useMemo(() => [...albumsById.values()].filter((album) => preferArtistIds.length > 0 && album.artists[0] === preferArtistIds[0]).map((album) => album.name), [albumsById, preferArtistIds]);

  const chosen = value && 'albumId' in value ? albumsById.get(value.albumId) : undefined;
  const text = value && 'name' in value ? t('Editor.newAlbum', { name: value.name }) : chosen ? chosen.name : value ? value.albumId : mixed ? t('Editor.multipleValues') : t('Editor.noAlbum');
  const placeholder = !value;

  return (
    <PickerPopover
      options={options}
      onPick={(option) => onChange({ albumId: option.id })}
      create={{ label: (name) => t('Editor.newAlbum', { name }), onCreate: (name) => onChange({ name }), reserved }}
      searchPlaceholder={t('Editor.searchAlbums')}
      trigger={
        <Button id={id} type="button" variant="outline" className={cn('w-full justify-between font-normal', placeholder && 'text-muted-foreground')}>
          <span className="truncate">{text}</span>
          <ChevronsUpDown className="opacity-50" />
        </Button>
      }
    />
  );
}
