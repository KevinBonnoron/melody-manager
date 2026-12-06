import { ExternalLink } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { getProviderInfoFromManifests } from '@/components/providers/provider-info';
import { Badge } from '@/components/ui/badge';
import { usePlugins } from '@/hooks/use-plugins';
import { cn, getProviderColor } from '@/lib/utils';

interface Props {
  origin: string;
  source?: string;
}

export function SourceLink({ origin, source }: Props) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const info = useMemo(() => (source ? getProviderInfoFromManifests(t, manifests)[source] : undefined), [t, manifests, source]);
  const label = info?.title ?? source ?? new URL(origin).hostname;
  const Icon = info?.icon;

  return (
    <a href={origin} target="_blank" rel="noopener noreferrer" title={t('SourceLink.open', { name: label })} className="inline-flex shrink-0">
      <Badge variant="secondary" className={cn('gap-1 transition-opacity hover:opacity-80', source && getProviderColor(source))}>
        {Icon && <Icon className="size-3" />}
        {label}
        <ExternalLink className="size-3" />
      </Badge>
    </a>
  );
}
