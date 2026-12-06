import { Check, Music2, User } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { artistNames, resolveAll, useAlbumsById, useArtistsById, useTracksById } from '@/hooks/use-library-index';
import { getAlbumCoverUrl, getArtistCoverUrl } from '@/lib/cover-url';
import { cn } from '@/lib/utils';

interface Props {
  kind: 'album' | 'artist';
  open: boolean;
  onOpenChange: (open: boolean) => void;
  ids: string[];
  /** Merges one source into the kept record; throws on failure. */
  onMerge: (sourceId: string, keepId: string) => Promise<void>;
  /** Called once per attempt with the sources merged and the error that stopped the rest (`null` when none). */
  onMerged: (merged: string[], keepId: string, error: unknown) => void;
}

interface Option {
  id: string;
  name: string;
  detail: string;
  image?: string;
}

export function MergeDialog({ open, onOpenChange, ...props }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && <MergeContent onOpenChange={onOpenChange} {...props} />}
    </Dialog>
  );
}

function useOptions(kind: Props['kind'], ids: string[]): Option[] {
  const { t } = useTranslation();
  const artistsById = useArtistsById();
  const albumsById = useAlbumsById();
  const tracksById = useTracksById();

  if (kind === 'album') {
    const counts = new Map<string, number>();
    for (const track of tracksById.values()) {
      counts.set(track.album, (counts.get(track.album) ?? 0) + 1);
    }
    return resolveAll(ids, albumsById).map((album) => {
      const count = counts.get(album.id) ?? 0;
      const artists = artistNames(album.artists, artistsById);
      return { id: album.id, name: album.name, detail: [artists, `${count} ${t('AlbumPage.tracks', { count })}`].filter(Boolean).join(' · '), image: getAlbumCoverUrl(album) };
    });
  }

  const albums = Array.from(albumsById.values());
  return resolveAll(ids, artistsById).map((artist) => {
    const count = albums.filter((album) => album.artists.includes(artist.id)).length;
    return { id: artist.id, name: artist.name, detail: `${count} ${t('ArtistPage.albums', { count })}`, image: getArtistCoverUrl(artist) };
  });
}

function MergeContent({ kind, ids, onOpenChange, onMerge, onMerged }: Omit<Props, 'open'>) {
  const { t } = useTranslation();
  const options = useOptions(kind, ids);
  const [keepId, setKeepId] = useState(ids[0]);
  const [busy, setBusy] = useState(false);
  const Placeholder = kind === 'album' ? Music2 : User;

  const merge = async () => {
    setBusy(true);
    const merged: string[] = [];
    let error: unknown = null;
    for (const id of ids) {
      if (id === keepId) {
        continue;
      }
      try {
        await onMerge(id, keepId);
        merged.push(id);
      } catch (cause) {
        error = cause;
        break;
      }
    }
    setBusy(false);
    onMerged(merged, keepId, error);
    // A failure before anything merged stays open to retry; after a partial merge the sources are gone.
    if (error === null || merged.length > 0) {
      onOpenChange(false);
    }
  };

  return (
    <DialogContent className="sm:max-w-2xl" closeButtonDisabled={busy} onEscapeKeyDown={(event) => busy && event.preventDefault()} onPointerDownOutside={(event) => busy && event.preventDefault()}>
      <DialogHeader>
        <DialogTitle>{t(kind === 'album' ? 'Selection.mergeAlbumsTitle' : 'Selection.mergeArtistsTitle', { count: options.length })}</DialogTitle>
        <DialogDescription>{t(kind === 'album' ? 'Selection.mergeAlbumsDescription' : 'Selection.mergeArtistsDescription')}</DialogDescription>
      </DialogHeader>

      <fieldset className="-mx-1 max-h-[50vh] space-y-2 overflow-y-auto px-1 py-1" disabled={busy}>
        <legend className="sr-only">{t(kind === 'album' ? 'Selection.keepAlbum' : 'Selection.keepArtist')}</legend>
        {options.map((option) => {
          const kept = option.id === keepId;
          return (
            <label key={option.id} className={cn('flex cursor-pointer items-center gap-3 rounded-lg border p-2 transition-colors has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring', kept ? 'border-primary bg-primary-soft' : 'border-border hover:bg-muted')}>
              <input type="radio" name="merge-keep" value={option.id} checked={kept} onChange={() => setKeepId(option.id)} className="sr-only" />
              <div className={cn('grid size-12 shrink-0 place-items-center overflow-hidden bg-muted', kind === 'artist' ? 'rounded-full' : 'rounded-md')}>{option.image ? <img src={option.image} alt="" className="h-full w-full object-cover" /> : <Placeholder className="size-5 text-muted-foreground" />}</div>
              <div className="min-w-0 flex-1">
                <p className={cn('line-clamp-2 break-words text-sm font-medium', kept && 'text-primary')}>{option.name}</p>
                {option.detail && <p className="truncate text-xs text-muted-foreground">{option.detail}</p>}
              </div>
              <span aria-hidden="true" className={cn('flex size-5 shrink-0 items-center justify-center rounded-full border', kept ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/40')}>
                {kept && <Check className="size-3.5" />}
              </span>
            </label>
          );
        })}
      </fieldset>

      <DialogFooter>
        <Button type="button" variant="outline" disabled={busy} onClick={() => onOpenChange(false)}>
          {t('Editor.cancel')}
        </Button>
        <Button type="button" disabled={busy} onClick={merge}>
          {busy ? t('Editor.merging') : t('Editor.merge')}
        </Button>
      </DialogFooter>
    </DialogContent>
  );
}
