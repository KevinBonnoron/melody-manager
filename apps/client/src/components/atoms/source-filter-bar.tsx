import { useTranslation } from 'react-i18next';
import { FilterChip, SourceFilterChip } from '@/components/atoms/filter-chip';
import { useActiveSources } from '@/hooks/use-active-sources';

interface Props {
  value: string;
  onChange: (source: string) => void;
}

export function SourceFilterBar({ value, onChange }: Props) {
  const { t } = useTranslation();
  const { active: activeProviders } = useActiveSources();
  if (activeProviders.length <= 1) {
    return null;
  }

  return (
    <div className="flex gap-1.5 flex-wrap">
      <FilterChip active={value === 'all'} onClick={() => onChange('all')}>
        {t('AppSidebar.allSources')}
      </FilterChip>

      {activeProviders.map((p) => (
        <SourceFilterChip key={p.id} provider={p.type} active={value === p.type} onClick={() => onChange(value === p.type ? 'all' : p.type)} />
      ))}
    </div>
  );
}
