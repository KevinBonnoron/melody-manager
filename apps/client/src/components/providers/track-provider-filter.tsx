import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { FilterChip, SourceFilterChip } from '@/components/atoms/filter-chip';
import { useProviders } from '@/hooks/use-providers';
import type { TrackProvider } from '@/shared';

interface Props<T> {
  selectedProvider: TrackProvider | 'all';
  onProviderChange: (provider: TrackProvider | 'all') => void;
  items: T[];
  getItemProviderIds: (item: T) => string[];
}

export function TrackProviderFilter<T>({ selectedProvider, onProviderChange, items, getItemProviderIds }: Props<T>) {
  const { t } = useTranslation();
  const { data = [] } = useProviders({ category: 'track', enabled: true });
  const trackProviders = data as TrackProvider[];
  const getProviderCount = useCallback(
    (provider: TrackProvider) => {
      return items.filter((item) => {
        const providerIds = getItemProviderIds(item);
        return providerIds.includes(provider.id);
      }).length;
    },
    [items, getItemProviderIds],
  );

  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="text-sm font-medium text-muted-foreground">{t('TrackProviderFilter.filterBy')}</span>

      <FilterChip active={selectedProvider === 'all'} onClick={() => onProviderChange('all')}>
        {t('TrackProviderFilter.all')}
        <span className="tabular-nums text-muted-foreground">{items.length}</span>
      </FilterChip>

      {trackProviders.map((trackProvider) => (
        <SourceFilterChip key={trackProvider.id} provider={trackProvider.type} active={selectedProvider !== 'all' && selectedProvider.id === trackProvider.id} onClick={() => onProviderChange(trackProvider)} count={getProviderCount(trackProvider)} />
      ))}
    </div>
  );
}
