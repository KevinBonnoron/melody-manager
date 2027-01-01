import { Loader2, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { LibrarySearch } from '@/clients/ask-melody.client';

type Props = { search: LibrarySearch; total: number } | { external: string; total?: number; loading: boolean };

export function SearchActivity(props: Props) {
  const { t } = useTranslation();
  const { total } = props;
  const { query, artist, album, genre, fromYear, toYear, offset } = 'search' in props ? props.search : {};
  const years = fromYear || toYear ? `${fromYear ?? '…'}–${toYear ?? '…'}` : undefined;
  const criteria = 'external' in props ? props.external : [query, artist, album, genre, years].filter(Boolean).join(' · ');
  return (
    <p className="flex items-start gap-2 text-xs leading-5 text-muted-foreground">
      {'external' in props && props.loading ? <Loader2 aria-hidden className="mt-0.5 size-3.5 shrink-0 animate-spin" /> : <Search aria-hidden className="mt-0.5 size-3.5 shrink-0" />}
      <span className="wrap-anywhere">
        {t('external' in props ? 'SearchPage.title' : 'AskMelody.searchedLibrary')}
        {criteria && ` · ${criteria}`}
        {total !== undefined && ` · ${t('AskMelody.searchMatches', { count: total })}`}
        {!!offset && ` · ${t('AskMelody.searchOffset', { start: offset + 1 })}`}
      </span>
    </p>
  );
}
