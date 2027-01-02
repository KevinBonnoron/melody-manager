import { useNavigate } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { playlistsClient } from '@/clients/playlists.client';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import type { Playlist } from '@/shared';

const MAX_TRACKS = 9999;

interface Props {
  onClose: () => void;
  playlist?: Playlist;
  initialName?: string;
  onSaved?: (message: string) => void;
  trackIds?: string[];
  elevated?: boolean;
  title?: string;
  description?: string;
}

export function PlaylistFormSheet({ onClose, playlist, initialName, onSaved, trackIds, elevated, title, description: summary }: Props) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [name, setName] = useState(initialName ?? playlist?.name ?? '');
  const [description, setDescription] = useState(playlist?.description ?? '');
  const trimmedName = name.trim();
  const trimmedDescription = description.trim();
  const nameChanged = trimmedName !== (playlist?.name ?? '').trim();
  const descriptionChanged = trimmedDescription !== (playlist?.description ?? '').trim();
  const tooMany = trackIds && trackIds.length > MAX_TRACKS;

  const submit = async () => {
    if (playlist) {
      await playlistsClient.update(playlist.id, {
        name: nameChanged ? trimmedName : undefined,
        description: descriptionChanged ? trimmedDescription : undefined,
      });
      const message = t('PlaylistPage.editSuccess', { name: trimmedName });
      toast.success(message);
      onSaved?.(message);
      return;
    }

    const created = await playlistsClient.create({ name: trimmedName, description: trimmedDescription || undefined, trackIds });
    const message = t('CreatePlaylist.created', { name: trimmedName });
    toast.success(message);
    onSaved?.(message);
    if (!trackIds) {
      void navigate({ to: '/playlists/$playlistId', params: { playlistId: created.id }, ignoreBlocker: true });
    }
  };

  return (
    <FormSheet
      elevated={elevated}
      title={title ?? t(playlist ? 'PlaylistPage.edit' : 'CreatePlaylist.title')}
      description={summary ?? (playlist || trackIds ? undefined : t('CreatePlaylist.description'))}
      dirty={nameChanged || descriptionChanged}
      valid={!!trimmedName && !tooMany}
      submitLabel={playlist ? undefined : t('CreatePlaylist.create')}
      savingLabel={playlist ? undefined : t('CreatePlaylist.creating')}
      onSubmit={submit}
      onClose={onClose}
    >
      <div className="space-y-2">
        <Label htmlFor="playlist-name">{t('CreatePlaylist.nameLabel')}</Label>
        <Input id="playlist-name" value={name} onChange={(event) => setName(event.target.value)} autoFocus />
      </div>
      <div className="space-y-2">
        <Label htmlFor="playlist-description">{t('CreatePlaylist.descriptionLabel')}</Label>
        <Textarea id="playlist-description" rows={3} className="field-sizing-fixed min-h-0" value={description} onChange={(event) => setDescription(event.target.value)} />
      </div>
      {tooMany && (
        <p role="alert" className="text-sm text-destructive">
          {t('CreatePlaylist.tooMany', { count: trackIds.length, max: MAX_TRACKS })}
        </p>
      )}
    </FormSheet>
  );
}
