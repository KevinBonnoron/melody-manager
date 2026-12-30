import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { getProviderInfoFromManifests } from '@/components/providers/provider-info';
import { ProviderMark } from '@/components/providers/provider-mark';
import { usePlugins } from '@/hooks/use-plugins';
import { cn } from '@/lib/utils';

interface FilterChipProps {
  active: boolean;
  onClick: () => void;
  children: ReactNode;
}

export function FilterChip({ active, onClick, children }: FilterChipProps) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        'filter-chip inline-flex items-center gap-2 px-3 py-1.5 text-[12.5px] font-medium border transition-colors whitespace-nowrap focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
        active ? 'bg-muted/50 border-primary-border text-foreground' : 'bg-transparent border-transparent text-muted-foreground hover:bg-muted/30',
      )}
    >
      {children}
    </button>
  );
}

interface SourceFilterChipProps {
  provider: string;
  active: boolean;
  onClick: () => void;
  count?: number;
}

export function SourceFilterChip({ provider, active, onClick, count }: SourceFilterChipProps) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const title = getProviderInfoFromManifests(t, manifests)[provider]?.title ?? provider;
  return (
    <FilterChip active={active} onClick={onClick}>
      <ProviderMark provider={provider} size="xs" />
      {title}
      {count !== undefined && <span className="tabular-nums text-muted-foreground">{count}</span>}
    </FilterChip>
  );
}
