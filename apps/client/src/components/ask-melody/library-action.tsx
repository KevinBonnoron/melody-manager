import { useLiveQuery } from '@tanstack/react-db';
import { Check, Disc3, Download, FileSearch, Heart, HeartOff, Image, ListEnd, ListMinus, ListMusic, ListOrdered, ListPlus, ListStart, Loader2, type LucideIcon, Merge, Music2, Pencil, Play, RefreshCw, Share2, Shuffle, Trash2, User, X } from 'lucide-react';
import { type ReactNode, useContext, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { z } from 'zod';
import { albumsClient } from '@/clients/albums.client';
import { artistsClient } from '@/clients/artists.client';
import { artworkClient } from '@/clients/artwork.client';
import { playlistsClient } from '@/clients/playlists.client';
import { albumCollection } from '@/collections/album.collection';
import { artistCollection } from '@/collections/artist.collection';
import { playlistCollection } from '@/collections/playlist.collection';
import { trackCollection } from '@/collections/track.collection';
import { ShareTrackDialog } from '@/components/albums/table/share-track-dialog';
import { inspector } from '@/components/editor/inspector-store';
import { MergeDialog } from '@/components/editor/merge-dialog';
import { useLeaveRemoved } from '@/components/editor/use-leave-removed';
import { PlaylistFormSheet } from '@/components/playlists/playlist-form-sheet';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { DialogClose } from '@/components/ui/dialog';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { byPosition } from '@/hooks/track-order';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useDateFormatter } from '@/hooks/use-date-formatter';
import { artistNames, type LibraryIndex, resolveAll, useLibraryIndex } from '@/hooks/use-library-index';
import { usePlayerState } from '@/hooks/use-player-state';
import { useRatings, useTrackRatings } from '@/hooks/use-ratings';
import { addable, queueable } from '@/lib/queue-order';
import { formatDuration } from '@/lib/utils';
import type { Album, Artist, Playlist, Track } from '@/shared';
import { PlayerTarget } from './player-action';

const name = z
  .string()
  .max(200)
  .trim()
  .min(1)
  .refine((value) => !/:\/\/|^\/\/|^www\.|^(javascript|data|mailto|file|spotify):|\p{Cc}/iu.test(value));
const track = z.union([z.strictObject({ kind: z.literal('track'), name, artist: name.optional() }), z.strictObject({ kind: z.literal('track'), current: z.literal(true) })]);
const album = z.union([z.strictObject({ kind: z.literal('album'), name, artist: name.optional() }), z.strictObject({ kind: z.literal('album'), current: z.literal(true) })]);
const artist = z.union([z.strictObject({ kind: z.literal('artist'), name }), z.strictObject({ kind: z.literal('artist'), current: z.literal(true) })]);
const music = z.union([track, album, artist]);
const target = z.union([music, z.strictObject({ kind: z.literal('playlist'), name })]);

export const libraryActionProps = z.discriminatedUnion('action', [
  z.strictObject({ action: z.enum(['play', 'shuffle', 'addToQueue', 'playNext', 'like', 'dislike', 'clearRating']), target }),
  z.strictObject({ action: z.literal('share'), target: track }),
  z.strictObject({ action: z.literal('createPlaylist'), name: name.optional(), target: target.optional() }),
  z.strictObject({ action: z.enum(['editPlaylist', 'deletePlaylist']), playlist: name }),
  z.strictObject({ action: z.literal('renamePlaylist'), playlist: name, name }),
  z.strictObject({ action: z.literal('addToPlaylist'), playlist: name, target }),
  z.strictObject({ action: z.literal('removeFromPlaylist'), playlist: name, target: track }),
  z.strictObject({ action: z.literal('moveInPlaylist'), playlist: name, target: track, position: z.int().min(1).max(9999) }),
  z.strictObject({ action: z.enum(['edit', 'delete']), target: music }),
  z.strictObject({ action: z.enum(['download', 'resync', 'check']), target: album }),
  z.strictObject({ action: z.literal('fetchArtwork'), target: z.union([artist, album]) }),
  z.strictObject({ action: z.literal('merge'), target: z.union([artist, album]), other: z.union([artist, album]) }).refine(({ target, other }) => target.kind === other.kind),
]);

type Props = z.infer<typeof libraryActionProps>;
type Target = z.infer<typeof target>;
type Item = { kind: 'track'; row: Track } | { kind: 'album'; row: Album } | { kind: 'artist'; row: Artist } | { kind: 'playlist'; row: Playlist };
type Done = (message: string) => void;

function normalized(value: string) {
  return value.trim().normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

function matchMusic(target: z.infer<typeof music>, library: LibraryIndex, current: string): Item[] {
  const { tracks, artists, albums } = library;
  if ('current' in target) {
    const row = tracks.get(current);
    if (!row) {
      return [];
    }
    if (target.kind === 'track') {
      return [{ kind: 'track', row }];
    }
    const release = albums.get(row.album);
    if (target.kind === 'album') {
      return release ? [{ kind: 'album', row: release }] : [];
    }
    return resolveAll(row.artists.length ? row.artists : release?.artists, artists).map((row) => ({ kind: 'artist', row }));
  }
  const needle = normalized(target.name);
  const credit = 'artist' in target && target.artist ? normalized(target.artist) : undefined;
  const credited = (ids: string[]) => credit === undefined || ids.some((id) => normalized(artists.get(id)?.name ?? '') === credit);
  const matches: Item[] = [];
  if (target.kind === 'track') {
    for (const row of tracks.values()) {
      if (normalized(row.title) === needle && credited(row.artists)) {
        matches.push({ kind: 'track', row });
      }
    }
  } else if (target.kind === 'album') {
    for (const row of albums.values()) {
      if (normalized(row.name) === needle && credited(row.artists)) {
        matches.push({ kind: 'album', row });
      }
    }
  } else {
    for (const row of artists.values()) {
      if (normalized(row.name) === needle) {
        matches.push({ kind: 'artist', row });
      }
    }
  }
  return matches;
}

function itemName(item: Item) {
  return item.kind === 'track' ? item.row.title : item.row.name;
}

function Identity({ item, distinguish }: { item: Item; distinguish: boolean }) {
  const { t } = useTranslation();
  const { albums, artists } = useLibraryIndex();
  const date = useDateFormatter();
  const Icon = { track: Music2, album: Disc3, artist: User, playlist: ListMusic }[item.kind];
  const info: (string | number | undefined)[] = [];
  if (item.kind === 'track') {
    info.push(artistNames(item.row.artists, artists), albums.get(item.row.album)?.name, formatDuration(item.row.duration), item.row.source);
  } else if (item.kind === 'album') {
    info.push(artistNames(item.row.artists, artists), item.row.year);
  } else if (item.kind === 'playlist') {
    const count = item.row.tracks.length;
    info.push(`${count} ${t('PlaylistPage.tracks', { count })}`, item.row.description);
  }
  if (distinguish) {
    info.push(date(item.row.created, true));
  }
  return (
    <span className="flex min-w-0 items-center gap-2.5 text-left">
      <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
        <Icon className="size-4" />
      </span>
      <span className="min-w-0">
        <span className="block text-sm font-medium">{itemName(item)}</span>
        <span className="block line-clamp-2 text-xs text-muted-foreground">{info.filter(Boolean).join(' · ')}</span>
      </span>
    </span>
  );
}

type RenderItem = (item: Item) => ReactNode;

function Matches({ items, missing, children }: { items: Item[]; missing: string; children: RenderItem }) {
  const { t } = useTranslation();
  const [picked, setPicked] = useState<string>();
  if (!items.length) {
    return <p>{missing}</p>;
  }
  const choosing = items.length > 1 || picked !== undefined;
  const match = choosing ? items.find(({ row }) => row.id === picked) : items[0];
  return (
    <>
      {choosing ? (
        <div className="space-y-1">
          {items.length > 1 && <p>{t('LibraryAction.choose')}</p>}
          <div className="max-h-44 space-y-1 overflow-y-auto p-1">
            {items.map((item) => (
              <Button key={item.row.id} size="sm" variant={picked === item.row.id ? 'secondary' : 'outline'} className="h-auto w-full justify-start py-2 whitespace-normal" aria-pressed={picked === item.row.id} onClick={() => setPicked(item.row.id)}>
                <Identity item={item} distinguish />
                {picked === item.row.id && <Check className="ml-auto" />}
              </Button>
            ))}
          </div>
        </div>
      ) : (
        <Identity item={items[0]} distinguish={false} />
      )}
      {match && (
        <div key={match.row.id} className="space-y-2">
          {children(match)}
        </div>
      )}
    </>
  );
}

function PlaylistMatches({ name, children }: { name: string; children: RenderItem }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { data, isReady, isError } = useLiveQuery({ query: (q) => q.from({ playlists: playlistCollection }) });
  if (isError || !isReady) {
    return <p>{t(isError ? 'AskMelody.libraryError' : 'AskMelody.libraryLoading')}</p>;
  }
  const needle = normalized(name);
  const items: Item[] = [];
  for (const row of data as unknown as Playlist[]) {
    if (row.owner !== user.id && !row.origin) {
      continue;
    }
    const display = row.type === 'smart' ? t(`SmartPlaylist.${row.name}`, row.name) : row.name;
    if (normalized(display) === needle || normalized(row.name) === needle) {
      items.push({ kind: 'playlist', row: display === row.name ? row : { ...row, name: display } });
    }
  }
  return (
    <Matches items={items} missing={t('SearchPage.noLibraryResults', { query: name })}>
      {children}
    </Matches>
  );
}

function Resolve({ target, children }: { target: Target; children: RenderItem }) {
  const { t } = useTranslation();
  const current = useContext(PlayerTarget);
  const library = useLibraryIndex();
  const items = useMemo(() => (target.kind === 'playlist' ? [] : matchMusic(target, library, current)), [target, library, current]);
  if (target.kind === 'playlist') {
    return <PlaylistMatches name={target.name}>{children}</PlaylistMatches>;
  }
  const query = 'name' in target ? [target.name, 'artist' in target && target.artist].filter(Boolean).join(' · ') : '';
  return (
    <Matches items={items} missing={query ? t('SearchPage.noLibraryResults', { query }) : t(current ? 'AskMelody.trackUnavailable' : 'AskMelody.noTrack')}>
      {children}
    </Matches>
  );
}

function tracksOf(item: Item, library: LibraryIndex) {
  switch (item.kind) {
    case 'track':
      return [item.row];
    case 'playlist':
      return resolveAll(item.row.tracks, library.tracks);
    case 'album':
      return library.trackList.filter((track) => track.album === item.row.id).sort(byPosition);
    case 'artist':
      return library.trackList.filter((track) => track.artists.includes(item.row.id));
  }
}

const buttonClass = 'h-auto min-h-8 max-w-full py-1.5 text-left whitespace-normal wrap-anywhere';

function Apply({ label, icon: Icon, active, apply }: { label: string; icon: LucideIcon; active?: boolean; apply: () => unknown }) {
  const { t } = useTranslation();
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);
  const accept = async () => {
    setPending(true);
    setFailed(false);
    try {
      await apply();
    } catch {
      setFailed(true);
    } finally {
      setPending(false);
    }
  };
  return (
    <>
      <Button size="sm" className={buttonClass} variant={active ? 'outline' : 'default'} disabled={pending || active} aria-busy={pending} onClick={accept}>
        {pending ? <Loader2 className="animate-spin" /> : active ? <Check /> : <Icon />}
        {label}
      </Button>
      {failed && (
        <p role="alert" className="text-destructive">
          {t('AskMelody.playerError')}
        </p>
      )}
    </>
  );
}

function Playback({ action, item }: { action: 'play' | 'shuffle' | 'playNext' | 'addToQueue'; item: Item }) {
  const { t } = useTranslation();
  const { play, addToQueue } = useMusicPlayer();
  const state = usePlayerState();
  const { isReady, isError, isDisliked } = useTrackRatings();
  const library = useLibraryIndex();
  const playable = useMemo(() => queueable(tracksOf(item, library), isDisliked), [item, library, isDisliked]);
  if (isError || !isReady) {
    return <p>{t(isError ? 'AskMelody.libraryError' : 'AskMelody.libraryLoading')}</p>;
  }
  if (!playable.length) {
    return <p>{t('AskMelody.noPlayable')}</p>;
  }
  if (action === 'play' || action === 'shuffle') {
    const shuffle = action === 'shuffle';
    return <Apply label={t(shuffle ? 'MusicPlayer.shufflePlay' : 'MusicPlayer.play')} icon={shuffle ? Shuffle : Play} apply={() => play(playable, { shuffle })} />;
  }
  const tracks = addable(state, playable);
  if (!tracks.length) {
    return <p>{t('LibraryAction.nowPlaying')}</p>;
  }
  const next = action === 'playNext';
  return (
    <Apply
      label={t(`QueueActions.${action}`)}
      icon={next ? ListStart : ListEnd}
      apply={async () => {
        if (await addToQueue(tracks, next ? 'next' : 'end')) {
          toast.success(t(next ? 'QueueActions.playingNext' : 'QueueActions.queued', { count: tracks.length }));
        }
      }}
    />
  );
}

function Rate({ action, item }: { item: Item; action: 'like' | 'dislike' | 'clearRating' }) {
  const { t } = useTranslation();
  const ratings = useRatings(item.kind);
  if (ratings.isError || !ratings.isReady) {
    return <p>{t(ratings.isError ? 'AskMelody.libraryError' : 'AskMelody.libraryLoading')}</p>;
  }
  const value = action === 'clearRating' ? null : action;
  const active = (ratings.ratingOf(item.row.id)?.value ?? null) === value;
  return <Apply label={t(`AskMelody.${action}`, { title: itemName(item) })} icon={value === 'like' ? Heart : value === 'dislike' ? HeartOff : X} active={active} apply={() => ratings.rate(item.row.id, value)?.when('settled')} />;
}

function PlaylistForm({ playlist, name, item, done }: { playlist?: Playlist; name?: string; item?: Item; done: Done }) {
  const { t } = useTranslation();
  const library = useLibraryIndex();
  const [ids, setIds] = useState<string[]>();
  const label = playlist ? (name ? t('LibraryAction.rename', { name: playlist.name, next: name }) : t('PlaylistPage.edit')) : [t('CreatePlaylist.create'), name].filter(Boolean).join(' · ');
  const tracks = item && tracksOf(item, library);
  if (tracks && !tracks.length) {
    return <p>{t('AskMelody.noPlayable')}</p>;
  }
  return (
    <>
      <Button size="sm" className={buttonClass} onClick={() => setIds(tracks?.map(({ id }) => id) ?? [])}>
        {playlist ? <Pencil /> : <ListPlus />}
        {label}
      </Button>
      {ids && <PlaylistFormSheet elevated playlist={playlist} initialName={name} trackIds={playlist ? undefined : ids} description={item ? itemName(item) : playlist?.name} onSaved={done} onClose={() => setIds(undefined)} />}
    </>
  );
}

type PlaylistRequest = Extract<Props, { playlist: string }>;

function PlaylistChange({ request, playlist, item, done }: { request: Extract<PlaylistRequest, { target: Target }>; playlist: Playlist; item: Item; done: Done }) {
  const { t } = useTranslation();
  const library = useLibraryIndex();
  const { tracks, id, name } = playlist;
  const [changed, setChanged] = useState(false);
  if (changed) {
    return <p role="alert">{t('LibraryAction.changed')}</p>;
  }
  if (request.action === 'addToPlaylist') {
    const source = tracksOf(item, library);
    if (!source.length) {
      return <p>{t('AskMelody.noPlayable')}</p>;
    }
    const existing = new Set(tracks);
    const additions = source.filter((track) => !existing.has(track.id));
    if (!additions.length) {
      return <p>{t('LibraryAction.alreadyAdded')}</p>;
    }
    if (tracks.length + additions.length > 9999) {
      return <p>{t('LibraryAction.tooMany')}</p>;
    }
    return (
      <Apply
        label={t('LibraryAction.add', { name })}
        icon={ListPlus}
        apply={async () => {
          await playlistsClient.addTracks(
            id,
            additions.map(({ id }) => id),
          );
          done(t('CreatePlaylist.added', { name }));
        }}
      />
    );
  }
  const track = item.row.id;
  const from = tracks.indexOf(track);
  if (from < 0) {
    return <p>{t('LibraryAction.notInPlaylist')}</p>;
  }
  const title = itemName(item);
  if (request.action === 'removeFromPlaylist') {
    return (
      <Apply
        label={t('LibraryAction.remove', { name })}
        icon={ListMinus}
        apply={async () => {
          await playlistsClient.removeTrack(id, track);
          done(t('LibraryAction.removed', { title, name }));
        }}
      />
    );
  }
  const { position } = request;
  if (position > tracks.length || from + 1 === position) {
    return <p>{t('LibraryAction.position', { count: tracks.length })}</p>;
  }
  return (
    <Apply
      label={t('LibraryAction.move', { name, from: from + 1, to: position })}
      icon={ListOrdered}
      apply={async () => {
        try {
          await playlistsClient.moveTrack(id, track, position, tracks);
        } catch (error) {
          if (!(error instanceof HttpError) || error.status !== 409) {
            throw error;
          }
          setChanged(true);
          return;
        }
        done(t('LibraryAction.moved', { title, name, position }));
      }}
    />
  );
}

function Delete({ item, done }: { item: Item; done: Done }) {
  const { t } = useTranslation();
  const [confirm, setConfirm] = useState(false);
  const group = { artist: 'ArtistPage', album: 'AlbumActionsMenu', track: 'TrackActionsMenu', playlist: 'PlaylistPage' }[item.kind];
  const name = itemName(item);
  const label = t(`${group}.delete`);
  const remove = async () => {
    if (item.kind === 'playlist') {
      await playlistsClient.delete(item.row.id);
    } else {
      const collection = { album: albumCollection, artist: artistCollection, track: trackCollection }[item.kind];
      await collection.delete(item.row.id).when('settled');
    }
    done(t(`${group}.deleteSuccess`, { name, title: name }));
  };
  return (
    <>
      <Button size="sm" variant="destructive" className={buttonClass} onClick={() => setConfirm(true)}>
        <Trash2 />
        {label}
      </Button>
      {confirm && <ConfirmDialog destructive title={t(`${group}.deleteConfirmTitle`)} description={t(`${group}.deleteConfirmDescription`, { name, title: name })} label={label} pendingLabel={t(`${group}.deleting`)} errorMessage={t(`${group}.deleteError`)} onConfirm={remove} onClose={() => setConfirm(false)} />}
    </>
  );
}

function ManagePlaylist({ request, done }: { request: PlaylistRequest; done: Done }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  return (
    <PlaylistMatches name={request.playlist}>
      {(item) => {
        if (item.kind !== 'playlist' || item.row.owner !== user.id || item.row.type !== 'manual' || item.row.origin) {
          return <p>{t('LibraryAction.readOnly')}</p>;
        }
        if (request.action === 'deletePlaylist') {
          return <Delete item={item} done={done} />;
        }
        if ('target' in request) {
          return <Resolve target={request.target}>{(source) => <PlaylistChange request={request} playlist={item.row} item={source} done={done} />}</Resolve>;
        }
        return <PlaylistForm playlist={item.row} name={'name' in request ? request.name : undefined} done={done} />;
      }}
    </PlaylistMatches>
  );
}

function MergeItems({ kind, first, second, done }: { kind: 'artist' | 'album'; first: string; second: string; done: Done }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const leaveRemoved = useLeaveRemoved();
  if (first === second) {
    return <p>{t('LibraryAction.same')}</p>;
  }
  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)}>
        <Merge />
        {t('Selection.merge')}
      </Button>
      <MergeDialog
        kind={kind}
        ids={[first, second]}
        open={open}
        onOpenChange={setOpen}
        onMerge={async (source, keep) => {
          await (kind === 'artist' ? artistsClient : albumsClient).merge(source, keep);
        }}
        onMerged={(removed, keep, error) => {
          if (error !== null) {
            toast.error(t('Editor.mergeError'));
          } else {
            done(t(kind === 'artist' ? 'Selection.artistsMerged' : 'Selection.albumsMerged', { count: removed.length }));
            leaveRemoved(kind, removed, keep);
          }
        }}
      />
    </>
  );
}

function AlbumFiles({ action, item }: { action: 'check' | 'resync' | 'download'; item: Extract<Item, { kind: 'album' }> }) {
  const { t } = useTranslation();
  const library = useLibraryIndex();
  const id = item.row.id;
  if (action === 'check') {
    return (
      <Apply
        label={t('AlbumActionsMenu.checkFiles')}
        icon={FileSearch}
        apply={async () => {
          const { checked, changed, lost } = await albumsClient.check(id);
          toast.success(changed === 0 ? t('AlbumActionsMenu.checkClean', { count: checked }) : t('AlbumActionsMenu.checkChanged', { count: changed, lost: t('AlbumActionsMenu.checkLost', { count: lost }) }));
        }}
      />
    );
  }
  const eligible = library.trackList.some((track) => track.album === id && (action === 'resync' ? track.metadata?.startTime !== undefined : track.availability !== 'file' && (track.origin.includes('youtube.com') || track.origin.includes('youtu.be'))));
  if (!eligible) {
    return <p>{t('LibraryAction.notAllowed')}</p>;
  }
  return (
    <Apply
      label={t(`AlbumActionsMenu.${action}`)}
      icon={action === 'download' ? Download : RefreshCw}
      apply={async () => {
        await albumsClient[action](id);
        toast.success(t(`AlbumActionsMenu.${action}Started`));
      }}
    />
  );
}

function Action({ item, request, done }: { item: Item; request: Exclude<Props, PlaylistRequest>; done: Done }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { action } = request;
  switch (action) {
    case 'createPlaylist':
      return <PlaylistForm name={request.name} item={item} done={done} />;
    case 'play':
    case 'shuffle':
    case 'playNext':
    case 'addToQueue':
      return <Playback action={action} item={item} />;
    case 'like':
    case 'dislike':
    case 'clearRating': {
      if (item.kind === 'playlist' && item.row.type === 'smart') {
        return <p>{t('LibraryAction.smartRating')}</p>;
      }
      return <Rate item={item} action={action} />;
    }
    case 'share':
      return item.kind === 'track' && item.row.availability !== 'none' ? (
        <ShareTrackDialog track={item.row}>
          <Button size="sm">
            <Share2 />
            {t('TrackActionsMenu.share')}
          </Button>
        </ShareTrackDialog>
      ) : (
        <p>{t('Track.unavailable')}</p>
      );
  }
  if (user.role !== 'admin' || item.kind === 'playlist') {
    return <p>{t('LibraryAction.notAllowed')}</p>;
  }
  const { kind, row } = item;
  switch (action) {
    case 'edit':
      return (
        <DialogClose asChild>
          <Button size="sm" onClick={() => inspector.openGuarded(kind, [row.id])}>
            <Pencil />
            {t('Selection.edit')}
          </Button>
        </DialogClose>
      );
    case 'delete':
      return <Delete item={item} done={done} />;
    case 'merge':
      return kind !== 'track' && <Resolve target={request.other}>{(other) => <MergeItems kind={kind} first={row.id} second={other.row.id} done={done} />}</Resolve>;
    case 'fetchArtwork':
      return (
        <Apply
          label={t('Selection.fetchArtwork')}
          icon={Image}
          apply={async () => {
            await artworkClient.fetchMissing(kind === 'artist' ? { artists: [row.id] } : { albums: [row.id] });
            toast.success(t('Selection.artworkStarted'));
          }}
        />
      );
    case 'download':
    case 'resync':
    case 'check':
      return item.kind === 'album' && <AlbumFiles action={action} item={item} />;
  }
}

export function LibraryAction(request: Props) {
  const { t } = useTranslation();
  const { loading } = useLibraryIndex();
  const [result, done] = useState<string>();
  const failed = trackCollection.status === 'error' || albumCollection.status === 'error' || artistCollection.status === 'error';
  if (result) {
    return (
      <p role="status" className="flex items-center gap-2 text-sm wrap-anywhere">
        <Check className="size-4 shrink-0 text-primary" />
        {result}
      </p>
    );
  }
  if (failed || loading.tracks || loading.albums || loading.artists) {
    return <p className="text-xs text-muted-foreground">{t(failed ? 'AskMelody.libraryError' : 'AskMelody.libraryLoading')}</p>;
  }
  return (
    <section className="min-w-0 space-y-2.5 rounded-xl border bg-card p-3 text-sm text-card-foreground shadow-sm wrap-anywhere">
      {'playlist' in request ? <ManagePlaylist request={request} done={done} /> : request.target ? <Resolve target={request.target}>{(item) => <Action request={request} item={item} done={done} />}</Resolve> : request.action === 'createPlaylist' && <PlaylistForm name={request.name} done={done} />}
    </section>
  );
}
