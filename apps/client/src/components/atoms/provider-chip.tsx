import { ExternalLink } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { getProviderInfoFromManifests } from '@/components/providers/provider-info';
import { ProviderMark } from '@/components/providers/provider-mark';
import { Badge } from '@/components/ui/badge';
import { usePlugins } from '@/hooks/use-plugins';
import { getSourceBadgeStyle } from '@/lib/source-colors';
import { cn } from '@/lib/utils';

interface Props {
  provider?: string;
  href?: string;
  /** Shows only the provider mark, with the provider name as tooltip and accessible name. */
  iconOnly?: boolean;
  className?: string;
}

export function ProviderChip({ provider, href, iconOnly = false, className }: Props) {
  const { t } = useTranslation();
  const { manifests } = usePlugins();
  const label = (provider && getProviderInfoFromManifests(t, manifests)[provider]?.title) ?? provider ?? (href ? new URL(href).hostname : '');
  if (iconOnly && provider) {
    return <ProviderMark provider={provider} label={label} className={className} />;
  }

  const chip = (
    <Badge variant="outline" className={cn(provider && 'pl-0.5', href && 'transition-opacity hover:opacity-80', className)} style={provider ? getSourceBadgeStyle(provider) : undefined}>
      {provider && <ProviderMark provider={provider} size="xs" />}
      <span className="truncate">{label}</span>
      {href && <ExternalLink />}
    </Badge>
  );

  if (!href) {
    return chip;
  }

  return (
    <a href={href} target="_blank" rel="noopener noreferrer" title={t('ProviderChip.open', { name: label })} onClick={(event) => event.stopPropagation()} className="inline-flex shrink-0">
      {chip}
    </a>
  );
}
