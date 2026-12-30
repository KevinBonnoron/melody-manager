import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { type AlbumEdit, albumsClient } from '@/clients/albums.client';
import { type ArtworkChange, ArtworkField, saveArtwork } from '@/components/artwork/artwork-field';
import { FormSheet } from '@/components/ui/form-sheet';
import { resolveAll, useAlbumsById } from '@/hooks/use-library-index';
import { albumTypeLabelKey } from '@/lib/album-type';
import { cn } from '@/lib/utils';
import { ALBUM_TYPES } from '@/shared';
import { ArtistMultiCombobox } from './artist-multi-combobox';
import { conflictOf, editErrorMessage } from './edit-errors';
import { commonValue, sameList } from './field-values';
import { Field, NumberInput, TextInput } from './inspector-fields';
import { inspector, useInspectorForm } from './inspector-store';
import { editAlbums } from './library-edits';
import { selection } from './selection';
import { useDraft } from './use-draft';
import { useLeaveRemoved } from './use-leave-removed';

const TYPE_OPTIONS = ['', ...ALBUM_TYPES] as const;

export function AlbumInspector({ ids, initial }: { ids: string[]; initial?: Partial<AlbumEdit> }) {
  const { t } = useTranslation();
  const albumsById = useAlbumsById();
  const leaveRemoved = useLeaveRemoved();
  const albums = useMemo(() => resolveAll(ids, albumsById), [ids, albumsById]);
  const { draft, dirtyCount, reset, force, change, typed, read } = useDraft<AlbumEdit>(initial);
  const [artwork, setArtwork] = useState<ArtworkChange>();
  const form = useInspectorForm(dirtyCount + (artwork ? 1 : 0));

  const original = useMemo(
    () => ({
      name: commonValue(albums.map((album) => album.name)),
      artists: commonValue(
        albums.map((album) => album.artists),
        sameList,
      ),
      year: commonValue(albums.map((album) => album.year || null)),
      type: commonValue(albums.map((album) => (album.typeLocked && album.type ? album.type : ''))),
    }),
    [albums],
  );
  const name = read('name', original.name);
  const artists = read('artists', original.artists);
  const year = read('year', original.year);
  const type = read('type', original.type);
  const valid = (draft.name === undefined || draft.name.trim() !== '') && (draft.artists === undefined || draft.artists.length > 0);

  const save = () => {
    const albumName = albums[0]?.name;
    if (dirtyCount > 0) {
      const set = draft.name === undefined ? draft : { ...draft, name: draft.name.trim() };
      editAlbums(ids, set).catch((error) => {
        const found = conflictOf(error);
        if (found?.code === 'album_exists' && ids.length === 1) {
          const description = t('Editor.albumExistsDescription', { name: set.name || albumName });
          toast.error(Object.keys(set).some((key) => key !== 'name') ? `${description} ${t('Editor.otherChangesNotSaved')}` : description, {
            duration: 10_000,
            action: { label: t('Editor.merge'), onClick: () => merge(found.conflictId, albumName) },
          });
        } else {
          toast.error(editErrorMessage(error, t('Editor.saveError')), { action: { label: t('Editor.editAgain'), onClick: () => inspector.openGuarded('album', ids, set) } });
        }
      });
    }
    if (artwork) {
      saveArtwork('album', ids[0], artwork).catch((error) => toast.error(editErrorMessage(error, t('Artwork.error'))));
    }
    selection.clear();
  };

  const merge = async (into: string, name: string | undefined) => {
    try {
      await albumsClient.merge(ids[0], into);
      toast.success(t('Editor.albumMerged', { name }));
      leaveRemoved('album', ids, into);
    } catch (error) {
      toast.error(editErrorMessage(error, t('Editor.mergeError')));
    }
  };

  return (
    <FormSheet {...form} title={albums.length === 1 ? albums[0].name : t('Editor.albumsTitle', { count: ids.length })} description={t('Editor.albumDescription')} valid={valid} onSubmit={save}>
      <Field label={t('Editor.name')} htmlFor="inspector-name" dirty={name.dirty} onReset={() => reset('name')}>
        <TextInput id="inspector-name" state={name} invalid={name.value?.trim() === ''} onChange={(value) => typed('name', value, original.name)} />
      </Field>

      <Field label={t('Editor.albumArtists')} dirty={artists.dirty} onReset={() => reset('artists')} hint={t('Editor.albumArtistsHint')}>
        <ArtistMultiCombobox value={artists.value ?? []} mixed={artists.mixed} onChange={(value) => change('artists', value, original.artists, sameList)} />
      </Field>

      <Field label={t('Editor.year')} htmlFor="inspector-year" dirty={year.dirty} onReset={() => reset('year')} onClear={year.mixed ? () => force('year', null) : undefined}>
        <NumberInput id="inspector-year" state={year} onChange={(value) => typed('year', value, original.year)} />
      </Field>

      <Field label={t('Editor.type')} dirty={type.dirty} onReset={() => reset('type')} hint={t('Editor.typeHelp')}>
        <div className="flex flex-wrap items-center gap-1.5">
          {TYPE_OPTIONS.map((option) => (
            <button
              type="button"
              key={option || 'auto'}
              aria-pressed={type.value === option}
              className={cn('rounded-full border px-3 py-1.5 text-xs font-medium transition-all', type.value === option ? 'border-primary bg-primary-soft text-primary' : 'border-border bg-card text-muted-foreground hover:text-foreground')}
              onClick={() => change('type', option, original.type)}
            >
              {option === '' ? t('Editor.typeAuto') : t(albumTypeLabelKey(option))}
            </button>
          ))}
          {type.mixed && <span className="text-sm text-muted-foreground">{t('Editor.multipleValues')}</span>}
        </div>
      </Field>

      {ids.length === 1 && <ArtworkField kind="album" id={ids[0]} change={artwork} onChange={setArtwork} />}
    </FormSheet>
  );
}
