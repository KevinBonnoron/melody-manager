import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import type { TrackEdit } from '@/clients/tracks.client';
import { FormSheet } from '@/components/ui/form-sheet';
import { resolveAll, useGenresById, useLibraryIndex, useTracksById } from '@/hooks/use-library-index';
import { type AlbumChoice, AlbumCombobox } from './album-combobox';
import { ArtistMultiCombobox } from './artist-multi-combobox';
import { editErrorMessage } from './edit-errors';
import { commonValue, genresResolved, sameList, sameSet } from './field-values';
import { GenreMultiCombobox } from './genre-multi-combobox';
import { Field, NumberInput, TextInput } from './inspector-fields';
import { inspector, useInspectorForm } from './inspector-store';
import { editTracks } from './library-edits';
import { selection } from './selection';
import { useDraft } from './use-draft';
import { useLeaveRemoved } from './use-leave-removed';

const sameAlbum = (a: AlbumChoice, b: AlbumChoice) => 'albumId' in a && 'albumId' in b && a.albumId === b.albumId;

export function TrackInspector({ ids, initial }: { ids: string[]; initial?: Partial<TrackEdit> }) {
  const { t } = useTranslation();
  const tracksById = useTracksById();
  const genresById = useGenresById();
  const { loading } = useLibraryIndex();
  const leaveRemoved = useLeaveRemoved();
  const tracks = useMemo(() => resolveAll(ids, tracksById), [ids, tracksById]);
  // Saving a genre list built from a partial index would remove the genres it has not loaded.
  const genresReady = !loading.genres && genresResolved(tracks, genresById);
  const { draft, dirtyCount, reset, force, change, typed, read } = useDraft<TrackEdit>(initial);
  const form = useInspectorForm(dirtyCount);

  const original = useMemo(() => {
    const genreNames = (genreIds: string[]) => genreIds.flatMap((id) => genresById.get(id)?.name ?? []);
    return {
      title: commonValue(tracks.map((track) => track.title)),
      artists: commonValue(
        tracks.map((track) => track.artists),
        sameList,
      ),
      album: commonValue(
        tracks.map((track): AlbumChoice => ({ albumId: track.album })),
        sameAlbum,
      ),
      trackNumber: commonValue(tracks.map((track) => track.metadata?.trackNumber ?? null)),
      discNumber: commonValue(tracks.map((track) => track.metadata?.discNumber ?? null)),
      year: commonValue(tracks.map((track) => track.metadata?.year ?? null)),
      genres: commonValue(
        tracks.map((track) => genreNames(track.genres ?? [])),
        sameSet,
      ),
    };
  }, [tracks, genresById]);
  const title = read('title', original.title);
  const artists = read('artists', original.artists);
  const album = read('album', original.album);
  const trackNumber = read('trackNumber', original.trackNumber);
  const discNumber = read('discNumber', original.discNumber);
  const year = read('year', original.year);
  const genres = read('genres', original.genres);
  const valid = (draft.title === undefined || draft.title.trim() !== '') && (draft.artists === undefined || draft.artists.length > 0);

  const save = () => {
    const set: TrackEdit = { ...draft };
    if (draft.title !== undefined) {
      set.title = draft.title.trim();
    }
    if (draft.genres !== undefined) {
      set.genres = [...new Set(draft.genres.map((name) => name.trim()).filter((name) => name !== ''))];
    }
    editTracks(ids, set, genresById)
      .then((result) => {
        if (result.albumId) {
          leaveRemoved('album', result.removedAlbumIds, result.albumId);
        }
      })
      .catch((error) => toast.error(editErrorMessage(error, t('Editor.saveError')), { action: { label: t('Editor.editAgain'), onClick: () => inspector.openGuarded('track', ids, set) } }));
    selection.clear();
  };

  return (
    <FormSheet {...form} title={tracks.length === 1 ? tracks[0].title : t('Editor.tracksTitle', { count: ids.length })} description={t('Editor.trackDescription')} valid={valid} onSubmit={save}>
      <Field label={t('Editor.trackTitle')} htmlFor="inspector-title" dirty={title.dirty} onReset={() => reset('title')}>
        <TextInput id="inspector-title" state={title} invalid={title.value?.trim() === ''} onChange={(value) => typed('title', value, original.title)} />
      </Field>

      <Field label={t('Editor.trackArtists')} dirty={artists.dirty} onReset={() => reset('artists')}>
        <ArtistMultiCombobox value={artists.value ?? []} mixed={artists.mixed} onChange={(value) => change('artists', value, original.artists, sameList)} />
      </Field>

      <Field label={t('Editor.album')} htmlFor="inspector-album" dirty={album.dirty} onReset={() => reset('album')} hint={t('Editor.albumMoveHint')}>
        <AlbumCombobox id="inspector-album" value={album.value} mixed={album.mixed} preferArtistIds={artists.value ?? tracks.flatMap((track) => track.artists)} onChange={(choice) => change('album', choice, original.album, sameAlbum)} />
      </Field>

      <div className="grid grid-cols-3 gap-3">
        <Field label={t('Editor.trackNumber')} htmlFor="inspector-track-number" dirty={trackNumber.dirty} onReset={() => reset('trackNumber')} onClear={trackNumber.mixed ? () => force('trackNumber', null) : undefined}>
          <NumberInput id="inspector-track-number" state={trackNumber} onChange={(value) => typed('trackNumber', value, original.trackNumber)} />
        </Field>
        <Field label={t('Editor.discNumber')} htmlFor="inspector-disc-number" dirty={discNumber.dirty} onReset={() => reset('discNumber')} onClear={discNumber.mixed ? () => force('discNumber', null) : undefined}>
          <NumberInput id="inspector-disc-number" state={discNumber} onChange={(value) => typed('discNumber', value, original.discNumber)} />
        </Field>
        <Field label={t('Editor.year')} htmlFor="inspector-year" dirty={year.dirty} onReset={() => reset('year')} onClear={year.mixed ? () => force('year', null) : undefined}>
          <NumberInput id="inspector-year" state={year} onChange={(value) => typed('year', value, original.year)} />
        </Field>
      </div>

      <Field label={t('Editor.genres')} dirty={genres.dirty} onReset={() => reset('genres')} hint={genresReady ? undefined : t('Editor.genresLoading')}>
        <GenreMultiCombobox value={genres.value ?? []} mixed={genres.mixed} disabled={!genresReady} onChange={(value) => change('genres', value, original.genres, sameSet)} />
      </Field>
    </FormSheet>
  );
}
