import { Link } from '@tanstack/react-router';
import { ChevronRight, Disc3, Loader2, Music2, Pause, Play, Search, User } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { albumCollection } from '@/collections/album.collection';
import { artistCollection } from '@/collections/artist.collection';
import { trackCollection } from '@/collections/track.collection';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { DialogClose } from '@/components/ui/dialog';
import { useMusicPlayer } from '@/contexts/music-player-context';
import { artistNames, useLibraryIndex } from '@/hooks/use-library-index';
import { getAlbumCoverUrl, getArtistCoverUrl } from '@/lib/cover-url';
import { fromTrack } from '@/lib/from-track';
import { cn, formatDuration } from '@/lib/utils';
import type { Album, Artist, Track } from '@/shared';
import type { MusicResult, PlaylistProps } from './response';

interface Props {
  kind: 'artist' | 'album' | 'track';
  results: MusicResult[];
  query?: string;
  artist?: string;
  album?: string;
  albumOnly?: boolean;
  tied?: number;
  order?: PlaylistProps['order'];
}

const rowClass = 'flex w-full items-center gap-2.5 rounded-lg p-2 text-left hover:bg-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring';

export function MusicResults({ kind, results, query, artist, album, albumOnly, order, tied }: Props) {
  const { t } = useTranslation();
  const { loading } = useLibraryIndex();
  const failed = artistCollection.status === 'error' || (kind !== 'artist' && albumCollection.status === 'error') || (kind === 'track' && trackCollection.status === 'error');
  if (failed || loading.artists || (kind !== 'artist' && loading.albums) || (kind === 'track' && loading.tracks)) {
    return <LibraryStatus failed={failed} />;
  }

  const ranked = order === 'popular' || order === 'leastPlayed';
  const heading = ranked ? t(order === 'popular' ? 'AskMelody.mostPlayed' : 'AskMelody.leastPlayed', { count: tied ?? results.length }) : t(`LibraryPage.${kind}s`);
  return (
    <section className="min-w-0 rounded-xl border bg-card p-1 text-card-foreground shadow-sm">
      <h3 className="px-2 pt-1.5 pb-1 text-xs font-semibold wrap-anywhere text-muted-foreground">{album ? `${heading} · ${album}` : heading}</h3>
      {albumOnly && <p className="px-2 py-1 text-xs text-muted-foreground">{t('AskMelody.albumRanking')}</p>}
      {tied && <p className="px-2 py-1 text-xs text-muted-foreground">{t('AskMelody.tiedTracks', { count: tied })}</p>}
      {kind === 'track' ? <TrackResults results={results} ranked={ranked} /> : <Discovery kind={kind} results={results} query={query} artist={artist} />}
    </section>
  );
}

function LibraryStatus({ failed }: { failed: boolean }) {
  const { t } = useTranslation();
  return (
    <p role={failed ? 'alert' : 'status'} className={cn('p-2 text-xs', failed ? 'text-destructive' : 'text-muted-foreground')}>
      {t(failed ? 'AskMelody.libraryError' : 'AskMelody.libraryLoading')}
    </p>
  );
}

function Discovery({ kind, results, query, artist }: Props) {
  const { t } = useTranslation();
  const { artists, albums } = useLibraryIndex();
  const index = kind === 'artist' ? artists : albums;
  if (!results.length) {
    return <p className="p-2 text-xs wrap-anywhere text-muted-foreground">{t('SearchPage.noLibraryResults', { query: query && artist ? `${artist} · ${query}` : query || artist })}</p>;
  }

  return (
    <ul>
      {results.map(({ id, name }) => (
        <li key={id ?? `suggestion:${name}`}>
          <DiscoveryLink result={(id && index.get(id)) || name} />
        </li>
      ))}
    </ul>
  );
}

function DiscoveryLink({ result }: { result: Artist | Album | string }) {
  const { t } = useTranslation();
  const { artists } = useLibraryIndex();
  if (typeof result === 'string') {
    return (
      <DialogClose asChild>
        <Link to="/search" search={{ q: result }} preload={false} className={rowClass}>
          <span className="grid size-10 shrink-0 place-items-center rounded-lg border border-dashed text-muted-foreground">
            <Search className="size-4" />
          </span>
          <Details name={result} subtitle={t('AskMelody.searchSuggestion')} />
        </Link>
      </DialogClose>
    );
  }

  if ('artists' in result) {
    const by = artistNames(result.artists, artists) || t('AlbumPage.unknownArtist');
    return (
      <DialogClose asChild>
        <Link to="/albums/$albumId" params={{ albumId: result.id }} className={rowClass}>
          <Cover kind="album" src={getAlbumCoverUrl(result)} />
          <Details name={result.name} subtitle={result.year ? `${by} · ${result.year}` : by} />
          <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
        </Link>
      </DialogClose>
    );
  }

  return (
    <DialogClose asChild>
      <Link to="/artists/$artistId" params={{ artistId: result.id }} className={rowClass}>
        <Cover kind="artist" src={getArtistCoverUrl(result)} />
        <Details name={result.name} subtitle={t('SearchPage.myLibrary')} />
        <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
      </Link>
    </DialogClose>
  );
}

function Cover({ kind, src }: { kind: Props['kind']; src?: string }) {
  const Icon = kind === 'artist' ? User : kind === 'album' ? Disc3 : Music2;
  return (
    <Avatar className={cn('size-10', kind !== 'artist' && 'rounded-lg')}>
      {src && <AvatarImage src={src} alt="" className="object-cover" />}
      <AvatarFallback className="rounded-none text-muted-foreground">
        <Icon className="size-5" />
      </AvatarFallback>
    </Avatar>
  );
}

function Details({ name, subtitle }: { name: string; subtitle: string }) {
  return (
    <span className="min-w-0 flex-1">
      <span className="block truncate text-sm font-medium" title={name}>
        {name}
      </span>
      <span className="block truncate text-xs text-muted-foreground">{subtitle}</span>
    </span>
  );
}

function TrackResults({ results, ranked }: { results: MusicResult[]; ranked: boolean }) {
  const { t } = useTranslation();
  const { tracks: index } = useLibraryIndex();
  const { tracks, plays } = useMemo(() => {
    const tracks: Track[] = [];
    const plays = ranked ? new Map<string, number>() : undefined;
    for (const { id, plays: count } of results) {
      const track = id && index.get(id);
      if (track) {
        tracks.push(track);
        if (count) {
          plays?.set(track.id, count);
        }
      }
    }
    return { tracks, plays };
  }, [results, index, ranked]);
  return tracks.length ? <PlayableTracks tracks={tracks} plays={plays} /> : <p className="p-2 text-xs text-muted-foreground">{t(ranked && !results.length ? 'AskMelody.noMatchingPlays' : 'AskMelody.noMatches')}</p>;
}

function PlayableTracks({ tracks, plays }: { tracks: Track[]; plays?: Map<string, number> }) {
  const { t } = useTranslation();
  const { albums, artists } = useLibraryIndex();
  const { currentTrack, isPlaying, isLoading, play, togglePlayPause } = useMusicPlayer();
  return (
    <ol>
      {tracks.map((track) => {
        const album = albums.get(track.album);
        const current = currentTrack?.id === track.id;
        const loading = current && isLoading;
        const pause = current && isPlaying;
        const count = plays?.get(track.id);
        return (
          <li key={track.id}>
            <button
              type="button"
              className={cn(rowClass, current && 'text-primary')}
              aria-label={loading ? t('MusicPlayer.loadingPlayback') : pause ? `${t('MusicPlayer.pause')} ${track.title}` : t('AskMelody.playTrack', { title: track.title })}
              disabled={loading}
              onClick={() => (current ? togglePlayPause() : play(fromTrack(track, tracks)))}
            >
              <Cover kind="track" src={album && getAlbumCoverUrl(album)} />
              <Details name={track.title} subtitle={artistNames(track.artists, artists) || album?.name || t('AlbumPage.unknownArtist')} />
              <span className="shrink-0 text-xs tabular-nums text-muted-foreground">{count ? t('Encore.plays', { count }) : formatDuration(track.duration)}</span>
              {loading ? <Loader2 className="size-4 shrink-0 animate-spin" /> : pause ? <Pause className="size-4 shrink-0" fill="currentColor" /> : <Play className="size-4 shrink-0" fill="currentColor" />}
            </button>
          </li>
        );
      })}
    </ol>
  );
}
