import { providerCollection } from '@/collections/provider.collection';
import { providerConfigCollection } from '@/collections/provider-config.collection';
import { refreshPluginsAfterWrite } from '@/hooks/use-plugins';
import type { Provider, ProviderConfig } from '@/shared';

export async function saveProviderConfig(type: string, config: ProviderConfig['config'], serverConfig?: ProviderConfig, createCategory?: Provider['category']) {
  let addedProviderId: string | undefined;
  if (createCategory) {
    addedProviderId = providerCollection.utils.newId();
    await providerCollection.insert({ id: addedProviderId, type, category: createCategory, enabled: true } as Provider).isPersisted.promise;
  }

  try {
    const tx = serverConfig
      ? providerConfigCollection.update(serverConfig.id, (draft) => {
          draft.config = config;
        })
      : providerConfigCollection.insert({ id: providerConfigCollection.utils.newId(), type, config } as ProviderConfig);
    await tx.isPersisted.promise;
  } catch (error) {
    if (addedProviderId) {
      await providerCollection.delete(addedProviderId).isPersisted.promise.catch((cleanup) => console.error(cleanup));
    }
    throw error;
  }

  await refreshPluginsAfterWrite();
}
