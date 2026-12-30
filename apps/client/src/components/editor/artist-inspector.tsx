import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { type ArtistEdit, artistsClient } from '@/clients/artists.client';
import { type ArtworkChange, ArtworkField, saveArtwork } from '@/components/artwork/artwork-field';
import { FormSheet } from '@/components/ui/form-sheet';
import { useArtistsById } from '@/hooks/use-library-index';
import { conflictOf, editErrorMessage } from './edit-errors';
import { commonValue } from './field-values';
import { Field, TextAreaInput, TextInput } from './inspector-fields';
import { inspector, useInspectorForm } from './inspector-store';
import { editArtist } from './library-edits';
import { selection } from './selection';
import { useDraft } from './use-draft';
import { useLeaveRemoved } from './use-leave-removed';

export function ArtistInspector({ id, initial }: { id: string; initial?: Partial<ArtistEdit> }) {
  const { t } = useTranslation();
  const artist = useArtistsById().get(id);
  const leaveRemoved = useLeaveRemoved();
  const { draft, dirtyCount, reset, typed, read } = useDraft<ArtistEdit>(initial);
  const [artwork, setArtwork] = useState<ArtworkChange>();
  const form = useInspectorForm(dirtyCount + (artwork ? 1 : 0));

  const original = useMemo(() => ({ name: commonValue(artist ? [artist.name] : []), bio: commonValue(artist ? [artist.bio ?? ''] : []) }), [artist]);
  const name = read('name', original.name);
  const bio = read('bio', original.bio);
  const valid = draft.name === undefined || draft.name.trim() !== '';

  const save = () => {
    const artistName = artist?.name;
    const nextName = draft.name?.trim();
    if (dirtyCount > 0) {
      const set = nextName === undefined ? draft : { ...draft, name: nextName };
      editArtist(id, set).catch((error) => {
        const found = conflictOf(error);
        if (found?.code === 'artist_exists') {
          const description = t('Editor.artistExistsDescription', { name: nextName });
          toast.error(set.bio === undefined ? description : `${description} ${t('Editor.otherChangesNotSaved')}`, {
            duration: 10_000,
            action: { label: t('Editor.merge'), onClick: () => merge(found.conflictId, artistName) },
          });
        } else {
          toast.error(editErrorMessage(error, t('Editor.saveError')), { action: { label: t('Editor.editAgain'), onClick: () => inspector.openGuarded('artist', [id], set) } });
        }
      });
    }
    if (artwork) {
      saveArtwork('artist', id, artwork).catch((error) => toast.error(editErrorMessage(error, t('Artwork.error'))));
    }
    selection.clear();
  };

  const merge = async (into: string, artistName: string | undefined) => {
    try {
      await artistsClient.merge(id, into);
      toast.success(t('Editor.artistMerged', { name: artistName }));
      leaveRemoved('artist', [id], into);
    } catch (error) {
      toast.error(editErrorMessage(error, t('Editor.mergeError')));
    }
  };

  return (
    <FormSheet {...form} title={artist?.name ?? ''} description={t('Editor.artistDescription')} valid={valid} onSubmit={save}>
      <Field label={t('Editor.name')} htmlFor="inspector-name" dirty={name.dirty} onReset={() => reset('name')} hint={t('Editor.artistNameHint')}>
        <TextInput id="inspector-name" state={name} invalid={name.value?.trim() === ''} onChange={(value) => typed('name', value, original.name)} />
      </Field>

      <Field label={t('Editor.bio')} htmlFor="inspector-bio" dirty={bio.dirty} onReset={() => reset('bio')}>
        <TextAreaInput id="inspector-bio" state={bio} onChange={(value) => typed('bio', value, original.bio)} />
      </Field>

      <ArtworkField kind="artist" id={id} change={artwork} onChange={setArtwork} />
    </FormSheet>
  );
}
