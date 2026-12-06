import { ImagePlus, Search, Trash2, Upload, User } from 'lucide-react';
import { type ClipboardEvent, type DragEvent, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { type ArtworkKind, artworkClient } from '@/clients/artwork.client';
import { Button } from '@/components/ui/button';
import { useAlbum } from '@/hooks/use-album';
import { useArtist } from '@/hooks/use-artists';
import { getAlbumCoverUrl, getArtistCoverUrl } from '@/lib/cover-url';
import { cn } from '@/lib/utils';
import { Field } from '../editor/inspector-fields';
import { ArtworkPickerDialog } from './artwork-picker-dialog';

/** Matches the size limit of the `cover` file field on the server. */
const MAX_UPLOAD_MB = 10;
const MAX_UPLOAD_BYTES = MAX_UPLOAD_MB * 1024 * 1024;

export type ArtworkChange = { type: 'remove' } | { type: 'file'; file: File } | { type: 'url'; url: string; preview: string };

export function saveArtwork(kind: ArtworkKind, id: string, change: ArtworkChange): Promise<unknown> {
  switch (change.type) {
    case 'remove':
      return artworkClient.remove(kind, id);
    case 'file':
      return artworkClient.upload(kind, id, change.file);
    case 'url':
      return artworkClient.setFromUrl(kind, id, change.url);
  }
}

interface Props {
  kind: ArtworkKind;
  id: string;
  change: ArtworkChange | undefined;
  onChange: (change: ArtworkChange | undefined) => void;
}

export function ArtworkField({ kind, id, change, onChange }: Props) {
  const { data: album } = useAlbum(kind === 'album' ? id : '');
  const { data: artist } = useArtist(kind === 'artist' ? id : '');
  const record = kind === 'album' ? album : artist;
  if (!record) {
    return null;
  }
  const saved = kind === 'album' && album ? getAlbumCoverUrl(album) : artist ? getArtistCoverUrl(artist) : undefined;
  return <ArtworkBlock kind={kind} id={id} name={record.name} saved={saved} missedAt={record.artworkMissedAt} change={change} onChange={onChange} />;
}

function usePreview(saved: string | undefined, change: ArtworkChange | undefined) {
  const file = change?.type === 'file' ? change.file : undefined;
  const objectUrl = useMemo(() => (file ? URL.createObjectURL(file) : undefined), [file]);
  useEffect(
    () => () => {
      if (objectUrl) {
        URL.revokeObjectURL(objectUrl);
      }
    },
    [objectUrl],
  );
  if (!change) {
    return saved;
  }
  return change.type === 'remove' ? undefined : change.type === 'file' ? objectUrl : change.preview;
}

function ArtworkBlock({ kind, id, name, saved, missedAt, change, onChange }: Omit<Props, 'id'> & { id: string; name: string; saved?: string; missedAt?: string }) {
  const { t, i18n } = useTranslation();
  const fileInput = useRef<HTMLInputElement>(null);
  const [searchOpen, setSearchOpen] = useState(false);
  const [dragging, setDragging] = useState(false);
  const imageUrl = usePreview(saved, change);

  const takeFile = (file: File | undefined) => {
    if (fileInput.current) {
      fileInput.current.value = '';
    }
    if (!file) {
      return;
    }
    if (!file.type.startsWith('image/')) {
      toast.error(t('Artwork.notImage'));
      return;
    }
    if (file.size > MAX_UPLOAD_BYTES) {
      toast.error(t('Artwork.tooLarge', { size: MAX_UPLOAD_MB }));
      return;
    }
    onChange({ type: 'file', file });
  };

  const takeUrl = (value: string) => {
    const url = value.trim();
    if (!isHttpUrl(url)) {
      toast.error(t('Artwork.notImageOrLink'));
      return;
    }
    onChange({ type: 'url', url, preview: url });
  };

  const take = (data: DataTransfer) => {
    const file = Array.from(data.files).find((item) => item.type.startsWith('image/'));
    if (file) {
      takeFile(file);
      return true;
    }
    const link =
      data
        .getData('text/uri-list')
        .split('\n')
        .find((line) => line && !line.startsWith('#')) ?? data.getData('text/plain');
    if (link) {
      takeUrl(link);
      return true;
    }
    return false;
  };

  const onPaste = (event: ClipboardEvent) => {
    if (take(event.clipboardData)) {
      event.preventDefault();
    }
  };

  const onDrop = (event: DragEvent) => {
    event.preventDefault();
    setDragging(false);
    take(event.dataTransfer);
  };

  const removeChange: ArtworkChange | undefined = saved ? { type: 'remove' } : undefined;
  const missed = !imageUrl && missedAt ? formatDate(missedAt, i18n.language) : undefined;
  return (
    <div onPaste={onPaste}>
      <Field label={t(`Artwork.titles.${kind}`)} dirty={change !== undefined} onReset={() => onChange(undefined)}>
        <div className="flex items-start gap-4">
          <div className="relative h-28 w-28 shrink-0">
            <button
              type="button"
              aria-label={t('Artwork.change', { name })}
              title={t('Artwork.change', { name })}
              className={cn('group/artwork relative grid h-full w-full place-items-center overflow-hidden bg-gradient-to-br from-primary/20 to-accent/20 outline-none focus-visible:ring-2 focus-visible:ring-ring', kind === 'artist' ? 'rounded-full' : 'rounded-md', dragging && 'ring-2 ring-primary')}
              onClick={() => fileInput.current?.click()}
              onDragOver={(event) => {
                event.preventDefault();
                setDragging(true);
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={onDrop}
            >
              {imageUrl ? <img src={imageUrl} alt={t('Artwork.alt', { name })} referrerPolicy="no-referrer" className="h-full w-full object-cover" /> : kind === 'artist' ? <User className="h-1/3 w-1/3 text-primary/60" aria-hidden /> : <ImagePlus className="h-1/3 w-1/3 text-primary/60" aria-hidden />}
              <span className={cn('absolute inset-0 grid place-items-center bg-background/60 text-foreground opacity-0 transition-opacity group-hover/artwork:opacity-100 group-focus-visible/artwork:opacity-100', dragging && 'opacity-100')}>
                <Upload className="size-6" />
              </span>
            </button>
            {imageUrl && (
              <Button
                type="button"
                variant="destructive"
                size="icon"
                className={cn('absolute size-7 rounded-full shadow-md', kind === 'artist' ? 'right-0.5 bottom-0.5' : '-right-2 -bottom-2')}
                aria-label={t('Artwork.remove')}
                title={t('Artwork.remove')}
                onClick={() => onChange(change && change.type !== 'remove' ? removeChange : { type: 'remove' })}
              >
                <Trash2 className="size-3.5" />
              </Button>
            )}
          </div>
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            <Button type="button" variant="outline" size="sm" className="self-start" onClick={() => setSearchOpen(true)}>
              <Search />
              {t('Artwork.search')}
            </Button>
            <p className="text-xs text-muted-foreground">{t('Artwork.dropHint')}</p>
            {missed && <p className="text-xs text-muted-foreground">{t('Artwork.missedHint', { date: missed })}</p>}
          </div>
        </div>
      </Field>
      <input ref={fileInput} type="file" accept="image/*" className="hidden" onChange={(event) => takeFile(event.target.files?.[0])} />
      <ArtworkPickerDialog kind={kind} id={id} name={name} open={searchOpen} onOpenChange={setSearchOpen} onPick={(candidate) => onChange({ type: 'url', url: candidate.url, preview: candidate.thumbUrl })} />
    </div>
  );
}

function isHttpUrl(value: string) {
  try {
    const { protocol } = new URL(value);
    return protocol === 'http:' || protocol === 'https:';
  } catch {
    return false;
  }
}

function formatDate(value: string, language: string) {
  const date = new Date(value.replace(' ', 'T'));
  return Number.isNaN(date.getTime()) ? undefined : date.toLocaleDateString(language, { day: '2-digit', month: 'short', year: 'numeric' });
}
