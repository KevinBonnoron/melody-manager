import { Link } from '@tanstack/react-router';
import { createContext, use, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { albumsClient } from '@/clients/albums.client';
import { artistsClient } from '@/clients/artists.client';
import { playlistsClient } from '@/clients/playlists.client';
import { searchClient } from '@/clients/search.client';
import { tracksClient } from '@/clients/tracks.client';
import { AlbumResultItem, ArtistResultItem, PlaylistResultItem, TrackResultItem } from '@/components/atoms/search-result-item';
import { Button } from '@/components/ui/button';
import { Command, CommandList } from '@/components/ui/command';
import { DialogClose } from '@/components/ui/dialog';
import { usePlugins } from '@/hooks/use-plugins';
import type { SearchResult } from '@/shared';
import type { ExternalSearchProps } from './response';
import { SearchActivity } from './search-activity';

type Result = 'loading' | 'unavailable' | 'error' | SearchResult[];

const importClients = { track: tracksClient, album: albumsClient, artist: artistsClient, playlist: playlistsClient };

function searchKey({ source, kind = 'track', query }: ExternalSearchProps) {
  return `${source ?? ''}:${kind}:${query}`;
}

export function useChatSearch() {
  const { t } = useTranslation();
  const [retries, setRetries] = useState<Map<string, Result>>(() => new Map());
  const [imports, setImports] = useState<Map<string, 'pending' | 'added'>>(() => new Map());
  const session = useRef<AbortController | null>(null);
  useEffect(() => () => session.current?.abort(), []);

  function clear() {
    session.current?.abort();
    session.current = null;
    setRetries(new Map());
    setImports(new Map());
  }

  function sessionSignal() {
    session.current ??= new AbortController();
    return session.current.signal;
  }

  async function retry(request: ExternalSearchProps) {
    const { query, kind = 'track', source } = request;
    const key = searchKey(request);
    const signal = sessionSignal();
    setRetries((current) => new Map(current).set(key, 'loading'));
    let result: Result;
    try {
      const response = await searchClient.search(query, kind, { source, signal });
      const matches = response.results.filter((item) => item.type === kind && (!source || item.provider === source));
      result = !matches.length && response.providerErrors.length ? 'error' : matches;
    } catch (error) {
      result = error instanceof HttpError && error.status === 403 ? 'unavailable' : 'error';
    }
    if (!signal.aborted) {
      setRetries((current) => new Map(current).set(key, result));
    }
  }

  async function add(item: SearchResult) {
    const { origin } = item;
    const title = item.type === 'track' ? item.title : item.name;
    const signal = sessionSignal();
    setImports((current) => new Map(current).set(origin, 'pending'));
    let added = false;
    try {
      await importClients[item.type].addFromUrl(origin);
      added = true;
      toast.success(t('GlobalSearch.addedSuccessfully', { title }));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('GlobalSearch.failedToAdd'));
    }
    if (signal.aborted) {
      return;
    }
    setImports((current) => {
      const next = new Map(current);
      if (added) {
        next.set(origin, 'added');
      } else {
        next.delete(origin);
      }
      return next;
    });
  }

  return { retries, retry, clear, imports, add };
}

export const ChatSearchContext = createContext<ReturnType<typeof useChatSearch> | null>(null);

export function ExternalSearch(request: ExternalSearchProps) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const session = use(ChatSearchContext);
  if (!session) {
    throw new Error('ExternalSearch requires a conversation');
  }
  const { query, source, kind = 'track' } = request;
  const { retries, retry, imports, add } = session;
  const result = request.results ?? retries.get(searchKey(request)) ?? request.error;
  const scope = source ? (manifests.find((mf) => mf.id === source)?.name ?? source) : t('AskMelody.allSources');
  const label = `${scope} · ${t(`GlobalSearch.${kind}s`)} · ${query}`;
  const loading = result === 'loading';
  const card = useRef<HTMLElement>(null);
  const wasLoading = useRef(loading);
  useLayoutEffect(() => {
    if (wasLoading.current && !loading) {
      card.current?.scrollIntoView({ block: 'nearest' });
    }
    wasLoading.current = loading;
  }, [loading]);
  return (
    <section ref={card} aria-label={label} className="min-w-0 scroll-m-3 space-y-2" aria-busy={loading}>
      <SearchActivity external={label} loading={loading} total={Array.isArray(result) ? result.length : undefined} />
      {result === 'unavailable' && (
        <p role="alert" className="text-sm text-muted-foreground">
          {t('SearchPage.sourceUnavailable')}{' '}
          <DialogClose asChild>
            <Link to="/sources" className="text-primary underline">
              {t('AskMelody.manageSources')}
            </Link>
          </DialogClose>
        </p>
      )}
      {result === 'error' && (
        <p role="alert" className="text-sm text-destructive">
          {t('GlobalSearch.failedToSearch')}
        </p>
      )}
      {(result === 'unavailable' || result === 'error') && (
        <Button size="sm" variant="outline" onClick={() => retry(request)}>
          {t('AskMelody.retry')}
        </Button>
      )}
      {Array.isArray(result) && result.length > 0 && (
        <Command shouldFilter={false} className="h-auto rounded-xl border bg-card text-card-foreground shadow-sm">
          <CommandList className="max-h-72 overscroll-contain">
            {result.map((item) => {
              const mf = manifests.find((provider) => provider.id === item.provider);
              const canAdd = mf?.importTypes?.includes(item.type) && !mf.unavailable?.import?.length;
              const state = imports.get(item.origin);
              const props = {
                status: state === 'added' ? { isInLibrary: true } : (item.libraryStatus ?? { isInLibrary: false }),
                showProvider: true,
                isAdding: state === 'pending',
                onAdd: canAdd ? () => add(item) : undefined,
              };
              switch (item.type) {
                case 'track':
                  return <TrackResultItem key={item.origin} result={item} {...props} />;
                case 'album':
                  return <AlbumResultItem key={item.origin} result={item} {...props} />;
                case 'artist':
                  return <ArtistResultItem key={item.origin} result={item} {...props} />;
                default:
                  return <PlaylistResultItem key={item.origin} result={item} {...props} />;
              }
            })}
          </CommandList>
        </Command>
      )}
    </section>
  );
}
