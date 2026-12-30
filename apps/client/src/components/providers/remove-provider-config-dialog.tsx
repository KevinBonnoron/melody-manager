import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { providerConfigCollection } from '@/collections/provider-config.collection';
import { refreshPluginsAfterWrite } from '@/hooks/use-plugins';
import { ConfirmDialog } from '../ui/confirm-dialog';

interface Props {
  title: string;
  configId: string;
  dropsLibrary?: boolean;
  beforeDelete?: () => Promise<void>;
  onClose: () => void;
}

export function RemoveProviderConfigDialog({ title, configId, dropsLibrary, beforeDelete, onClose }: Props) {
  const { t } = useTranslation();
  return (
    <ConfirmDialog
      destructive
      title={t('ProviderCardActions.removeServerSettingsConfirmTitle')}
      description={t(dropsLibrary ? 'ProviderCardActions.removeServerSettingsDropsLibrary' : 'ProviderCardActions.removeServerSettingsConfirmDescription', { title })}
      label={t('ProviderCardActions.delete')}
      pendingLabel={t('ProviderCardActions.deleting')}
      errorMessage={t('ProviderCardActions.providerSaveError', { title })}
      onConfirm={async () => {
        await beforeDelete?.();
        await providerConfigCollection.delete(configId).isPersisted.promise;
        await refreshPluginsAfterWrite();
        toast.success(t('ProviderCardActions.serverSettingsRemoved', { title }));
      }}
      onClose={onClose}
    />
  );
}
