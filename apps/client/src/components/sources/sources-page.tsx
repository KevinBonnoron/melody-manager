import { eq, useLiveQuery } from '@tanstack/react-db';
import { Music2, Pencil, Plug, RefreshCw, SlidersHorizontal, Trash2, Unlink } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { libraryClient } from '@/clients/library.client';
import { connectionCollection } from '@/collections/connection.collection';
import { providerCollection } from '@/collections/provider.collection';
import { providerConfigCollection } from '@/collections/provider-config.collection';
import { trackCollection } from '@/collections/track.collection';
import { FetchMissingArtworkButton } from '@/components/artwork/fetch-missing-artwork-button';
import { ActiveProviderCard, AvailableProviderCard, ProviderAction, ProviderMetric, ProviderSection, ProviderSummary } from '@/components/providers/provider-cards';
import { ProviderConfigSheet, ProviderConnectionSheet } from '@/components/providers/provider-form-sheet';
import { getProviderInfoFromManifests, type ProviderIcon } from '@/components/providers/provider-info';
import { ProviderMark } from '@/components/providers/provider-mark';
import { RemoveProviderConfigDialog } from '@/components/providers/remove-provider-config-dialog';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { useAuthUser } from '@/hooks/use-auth-user';
import { usePlugins } from '@/hooks/use-plugins';
import type { Connection, Provider, ProviderConfig, Track } from '@/shared';
import { getSourceStatus, getTrackProviders, isSourceInUse, isUserConnectable, ownsItsLibrary, type SourceStatus } from './source-status';

interface SourceMetrics {
  tracks: number;
  albums: number;
  artists: number;
}

export function SourcesPage() {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { manifests } = usePlugins();
  const [connecting, setConnecting] = useState<string | null>(null);
  const [configuring, setConfiguring] = useState<string | null>(null);
  const { data: providers = [] } = useLiveQuery({ query: (q) => q.from({ providers: providerCollection }).where(({ providers }) => eq(providers.enabled, true)) });
  const { data: connections = [] } = useLiveQuery({ query: (q) => q.from({ connections: connectionCollection }).where(({ connections }) => eq(connections.user, user.id)) });
  const { data: tracks = [] } = useLiveQuery({ query: (q) => q.from({ tracks: trackCollection }) });
  const isAdmin = user.role === 'admin';
  const { data: serverConfigs = [] } = useLiveQuery({ query: (q) => q.from({ configs: providerConfigCollection }) });

  const allTrackProviders = useMemo(() => getTrackProviders(providers as Provider[]), [providers]);
  const linkedTypes = useMemo(() => new Set((connections as Connection[]).map((c) => c.type)), [connections]);
  const providerInfo = useMemo(() => getProviderInfoFromManifests(t, manifests), [t, manifests]);

  const metricsByType = useMemo(() => {
    const acc = new Map<string, { tracks: number; albums: Set<string>; artists: Set<string> }>();
    for (const track of tracks as Track[]) {
      let entry = acc.get(track.source);
      if (!entry) {
        entry = { tracks: 0, albums: new Set(), artists: new Set() };
        acc.set(track.source, entry);
      }

      entry.tracks += 1;
      if (track.album) {
        entry.albums.add(track.album);
      }

      for (const artistId of track.artists ?? []) {
        entry.artists.add(artistId);
      }
    }

    return new Map([...acc].map(([type, e]) => [type, { tracks: e.tracks, albums: e.albums.size, artists: e.artists.size } satisfies SourceMetrics]));
  }, [tracks]);

  const statusOf = (type: string) => getSourceStatus(type, manifests, linkedTypes, (metricsByType.get(type)?.tracks ?? 0) > 0);
  const connectableOf = (type: string) => isUserConnectable(type, manifests);
  const activeProviders = allTrackProviders.filter((p) => isSourceInUse(statusOf(p.type)));
  const availableProviders = allTrackProviders.filter((p) => !isSourceInUse(statusOf(p.type)));

  if (allTrackProviders.length === 0) {
    return <p className="text-muted-foreground text-sm">{t('SourcesPage.none')}</p>;
  }

  return (
    <div>
      <ProviderSummary
        metrics={
          <>
            <ProviderMetric value={activeProviders.length} label={t('ProvidersPage.activeSources')} />
            <ProviderMetric value={tracks.length} label={t('ProvidersPage.aggregatedTracks')} />
          </>
        }
      >
        {isAdmin && <FetchMissingArtworkButton />}
        {activeProviders.map((p) => (
          <ProviderMark key={p.id} provider={p.type} size="md" icon={providerInfo[p.type]?.icon ?? Music2} label={providerInfo[p.type]?.title ?? p.type} />
        ))}
      </ProviderSummary>

      {activeProviders.length > 0 && (
        <ProviderSection title={t('ProvidersPage.activeSources')}>
          {activeProviders.map((p) => {
            const info = providerInfo[p.type];
            const connection = connections.find((c) => c.type === p.type);
            const canConnect = connectableOf(p.type) && (!connection?.enabled || !!info?.connectionFields?.length);
            return (
              <ConnectedCard
                key={p.id}
                provider={p}
                title={info?.title ?? p.type}
                icon={info?.icon ?? Music2}
                status={statusOf(p.type)}
                metrics={metricsByType.get(p.type) ?? { tracks: 0, albums: 0, artists: 0 }}
                connectionId={connection?.id}
                serverConfig={isAdmin ? (serverConfigs as ProviderConfig[]).find((c) => c.type === p.type) : undefined}
                onConfigure={isAdmin && info?.fields?.length ? () => setConfiguring(p.type) : undefined}
                onConnect={canConnect ? () => setConnecting(p.type) : undefined}
                ownsLibrary={isAdmin && ownsItsLibrary(p.type, manifests)}
              />
            );
          })}
        </ProviderSection>
      )}

      {availableProviders.length > 0 && (
        <ProviderSection title={t('ProvidersPage.addSource')} description={t('ProvidersPage.addSourceDescription')}>
          {availableProviders.map((p) => (
            <AvailableProviderCard
              key={p.id}
              type={p.type}
              title={providerInfo[p.type]?.title ?? p.type}
              subtitle={providerInfo[p.type]?.description}
              icon={providerInfo[p.type]?.icon ?? Music2}
              onConfigure={isAdmin && providerInfo[p.type]?.fields?.length ? () => setConfiguring(p.type) : undefined}
              onConnect={connectableOf(p.type) ? () => setConnecting(p.type) : undefined}
            />
          ))}
        </ProviderSection>
      )}
      {connecting && <ProviderConnectionSheet type={connecting} onClose={() => setConnecting(null)} />}
      {isAdmin && configuring && <ProviderConfigSheet type={configuring} onClose={() => setConfiguring(null)} />}
    </div>
  );
}

function ConnectedCard({
  provider,
  title,
  icon: Icon,
  status,
  metrics,
  connectionId,
  serverConfig,
  onConfigure,
  onConnect,
  ownsLibrary,
}: {
  provider: Provider;
  title: string;
  icon: ProviderIcon;
  status: SourceStatus;
  metrics: SourceMetrics;
  connectionId?: string;
  serverConfig?: ProviderConfig;
  onConfigure?: () => void;
  onConnect?: () => void;
  ownsLibrary: boolean;
}) {
  const { t } = useTranslation();
  const [disconnectOpen, setDisconnectOpen] = useState(false);
  const [removeConfigOpen, setRemoveConfigOpen] = useState(false);
  const scan = async () => {
    try {
      await libraryClient.scan();
      toast.success(t('SourcesPage.scanStarted', { title }));
    } catch (error) {
      console.error(error);
      toast.error(t('SourcesPage.scanError', { title }));
    }
  };

  return (
    <>
      <ActiveProviderCard
        type={provider.type}
        title={title}
        icon={Icon}
        to="/sources/$type"
        active={status === 'linked' || status === 'active'}
        status={t(`SourcesPage.status.${status}`)}
        metrics={
          <>
            <ProviderMetric value={metrics.tracks} label={t('SourcesPage.tracks', { count: metrics.tracks })} />
            <ProviderMetric value={metrics.albums} label={t('SourcesPage.albums', { count: metrics.albums })} />
            <ProviderMetric value={metrics.artists} label={t('SourcesPage.artists', { count: metrics.artists })} />
          </>
        }
      >
        {ownsLibrary && <ProviderAction icon={RefreshCw} label={t('SourcesPage.scan')} onClick={scan} />}
        {onConfigure && <ProviderAction icon={SlidersHorizontal} label={t('SourcesPage.serverSettings')} onClick={onConfigure} />}
        {onConnect && <ProviderAction icon={connectionId ? Pencil : Plug} label={connectionId ? t('ProviderCardActions.edit') : t('AppSidebar.connect')} onClick={onConnect} />}
        {connectionId && <ProviderAction icon={Unlink} label={t('ProviderCardActions.disconnect')} destructive onClick={() => setDisconnectOpen(true)} />}
        {serverConfig && <ProviderAction icon={Trash2} label={t('ProviderCardActions.removeServerSettings')} destructive onClick={() => setRemoveConfigOpen(true)} />}
      </ActiveProviderCard>
      {connectionId && disconnectOpen && (
        <ConfirmDialog
          destructive
          title={t('ProviderCardActions.disconnectConfirmTitle')}
          description={t('ProviderCardActions.disconnectConfirmDescription', { title })}
          label={t('ProviderCardActions.disconnect')}
          pendingLabel={t('ProviderCardActions.disconnecting')}
          errorMessage={t('ProviderCardActions.providerDisconnectError', { title })}
          onConfirm={async () => {
            await connectionCollection.delete(connectionId).isPersisted.promise;
            toast.success(t('ProviderCardActions.providerDisconnectedSuccess', { title }));
          }}
          onClose={() => setDisconnectOpen(false)}
        />
      )}
      {serverConfig && removeConfigOpen && <RemoveProviderConfigDialog configId={serverConfig.id} title={title} dropsLibrary={ownsLibrary} onClose={() => setRemoveConfigOpen(false)} />}
    </>
  );
}
