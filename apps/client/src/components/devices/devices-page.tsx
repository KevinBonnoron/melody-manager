import { Speaker } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { usePageHeader } from '@/components/layout/page-header';
import { AvailableProviderCard, ProviderMetric, ProviderSection, ProviderSummary } from '@/components/providers/provider-cards';
import { getProviderInfoFromManifests } from '@/components/providers/provider-info';
import { ProviderMark } from '@/components/providers/provider-mark';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useDeviceProviders } from '@/hooks/use-device-providers';
import { useDevices } from '@/hooks/use-devices';
import { usePlugins } from '@/hooks/use-plugins';
import { useUndecidedSpeakers } from '@/hooks/use-speakers';
import { DeviceCard } from './device-card';
import { DiscoveredSpeakersBanner } from './discovered-speakers-banner';
import { SpeakerAddressesSheet } from './speaker-addresses-sheet';

export function DevicesPage() {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const deviceProviders = useDeviceProviders();
  const { speakers } = useDevices();
  const user = useAuthUser();
  const undecided = useUndecidedSpeakers();
  const providerInfo = useMemo(() => getProviderInfoFromManifests(t, manifests), [t, manifests]);

  const on = useMemo(() => deviceProviders.filter((p) => p.enabled), [deviceProviders]);
  const off = useMemo(() => deviceProviders.filter((p) => !p.enabled), [deviceProviders]);

  const [configuring, setConfiguring] = useState<string | null>(null);
  const configured = deviceProviders.find((p) => p.type === configuring);

  const toReview = useMemo(() => {
    if (user.role !== 'admin') {
      return [];
    }

    return deviceProviders.map((provider) => ({ provider, found: undecided.filter((device) => device.type === provider.type) })).filter((entry) => entry.found.length > 0);
  }, [deviceProviders, undecided, user.role]);

  usePageHeader({ title: t('DevicesPage.title'), description: t('DevicesPage.description') });

  if (deviceProviders.length === 0) {
    return <p className="text-muted-foreground text-sm">{t('DevicesPage.none')}</p>;
  }

  return (
    <div>
      {toReview.map(({ provider, found }) => (
        <DiscoveredSpeakersBanner key={provider.id} type={provider.type} title={providerInfo[provider.type]?.title ?? provider.type} found={found} onConfigure={() => setConfiguring(provider.type)} />
      ))}

      <ProviderSummary
        metrics={
          <>
            <ProviderMetric value={on.length} label={t('DevicesPage.activeKinds')} />
            <ProviderMetric value={speakers.length} label={t('DevicesPage.foundDevices')} />
          </>
        }
      >
        {on.map(({ id, type }) => (
          <ProviderMark key={id} provider={type} size="md" icon={providerInfo[type]?.icon ?? Speaker} label={providerInfo[type]?.title ?? type} />
        ))}
      </ProviderSummary>

      {on.length > 0 && (
        <ProviderSection title={t('DevicesPage.activeSection')}>
          {on.map((provider) => (
            <DeviceCard key={provider.id} provider={provider} title={providerInfo[provider.type]?.title ?? provider.type} icon={providerInfo[provider.type]?.icon ?? Speaker} found={speakers.filter((s) => s.type === provider.type).length} onConfigure={() => setConfiguring(provider.type)} />
          ))}
        </ProviderSection>
      )}

      {off.length > 0 && (
        <ProviderSection title={t('DevicesPage.addSection')} description={t('DevicesPage.addSectionDescription')}>
          {off.map(({ id, type }) => {
            const info = providerInfo[type];
            const title = info?.title ?? type;
            return <AvailableProviderCard key={id} type={type} title={title} subtitle={info?.description} icon={info?.icon ?? Speaker} label={t('DevicesPage.settings', { title })} onConfigure={user.role === 'admin' ? () => setConfiguring(type) : undefined} />;
          })}
        </ProviderSection>
      )}

      {user.role === 'admin' && configured && <SpeakerAddressesSheet provider={configured} title={providerInfo[configured.type]?.title ?? configured.type} onClose={() => setConfiguring(null)} />}
    </div>
  );
}
