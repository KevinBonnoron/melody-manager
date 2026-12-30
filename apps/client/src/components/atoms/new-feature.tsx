import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import type { Preferences } from '@/lib/preferences';
import { usePreferences } from '@/providers/PreferencesProvider';

export function useNewFeature(feature: keyof Preferences['seen'], active = false) {
  const { preferences, update } = usePreferences();
  const isNew = !preferences.seen[feature];
  useEffect(() => {
    if (active && isNew) {
      update({ seen: { [feature]: true } });
    }
  }, [active, feature, isNew, update]);
  return { isNew: isNew && !active };
}

export function NewBadge({ dot = false }: { dot?: boolean }) {
  const { t } = useTranslation();
  if (dot) {
    return <span aria-hidden="true" className="absolute -right-0.5 -top-0.5 size-2.5 rounded-full bg-primary ring-2 ring-background" />;
  }
  return <Badge className="ml-auto border-primary-border bg-primary-soft px-2 text-[11px] font-semibold text-[var(--ink-accent)]">{t('common.new')}</Badge>;
}
