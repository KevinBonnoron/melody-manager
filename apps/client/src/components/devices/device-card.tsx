import { SlidersHorizontal, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { providerCollection } from '@/collections/provider.collection';
import { ActiveProviderCard, ProviderAction, ProviderMetric } from '@/components/providers/provider-cards';
import type { ProviderIcon } from '@/components/providers/provider-info';
import { RemoveProviderConfigDialog } from '@/components/providers/remove-provider-config-dialog';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useSpeakers } from '@/hooks/use-speakers';
import type { Provider } from '@/shared';

export function DeviceCard({ provider, title, icon: Icon, found, onConfigure }: { provider: Provider; title: string; icon: ProviderIcon; found: number; onConfigure: () => void }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const isAdmin = user.role === 'admin';
  const { speakers, configId } = useSpeakers(provider.type);
  const [removeOpen, setRemoveOpen] = useState(false);

  const turnOff = async () => {
    await providerCollection.update(provider.id, (draft) => {
      draft.enabled = false;
    }).isPersisted.promise;
  };

  return (
    <>
      <ActiveProviderCard
        type={provider.type}
        title={title}
        icon={Icon}
        to="/devices/$type"
        active={provider.enabled}
        status={provider.enabled ? t('DevicesPage.on') : t('DevicesPage.off')}
        metrics={
          <>
            <ProviderMetric value={found} label={t('DevicesPage.answering')} />
            <ProviderMetric value={speakers.length} label={t('DevicesPage.known')} />
          </>
        }
      >
        {isAdmin && <ProviderAction icon={SlidersHorizontal} label={t('DevicesPage.settings', { title })} onClick={onConfigure} />}
        {isAdmin && configId && <ProviderAction icon={Trash2} label={t('ProviderCardActions.removeServerSettings')} destructive onClick={() => setRemoveOpen(true)} />}
      </ActiveProviderCard>
      {configId && removeOpen && <RemoveProviderConfigDialog configId={configId} title={title} onClose={() => setRemoveOpen(false)} beforeDelete={turnOff} />}
    </>
  );
}
