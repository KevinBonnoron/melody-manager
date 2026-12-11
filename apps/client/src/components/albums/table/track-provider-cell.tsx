import { ProviderChip } from '@/components/atoms/provider-chip';
import { Badge } from '@/components/ui/badge';
import type { Track } from '@/shared';

interface Props {
  track: Track;
}

export function TrackProviderCell({ track }: Props) {
  const providerType = track.source;
  if (!providerType) {
    return (
      <Badge variant="outline" className="text-muted-foreground">
        Unknown
      </Badge>
    );
  }

  return <ProviderChip provider={providerType} iconOnly />;
}
