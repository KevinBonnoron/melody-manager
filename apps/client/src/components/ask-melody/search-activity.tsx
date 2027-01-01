import { Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { LibrarySearch } from '@/clients/ask-melody.client';

type Props = { search: LibrarySearch; total: number };

export function SearchActivity(props: Props) {
  const { t } = useTranslation();
  const { total } = props;
  const { query, artist, album, genre, fromYear, toYear, offset } = props.search;
  const years = fromYear || toYear ? `${fromYear ?? '…'}–${toYear ?? '…'}` : undefined;
  const criteria = [query, artist, album, genre, years].filter(Boolean).join(' · ');
  return (
    <p className="flex items-start gap-2 text-xs leading-5 text-muted-foreground">
      <Search aria-hidden className="mt-0.5 size-3.5 shrink-0" />
      <span className="wrap-anywhere">
        {t('AskMelody.searchedLibrary')}
        {criteria && ` · ${criteria}`}
        {` · ${t('AskMelody.searchMatches', { count: total })}`}
        {!!offset && ` · ${t('AskMelody.searchOffset', { start: offset + 1 })}`}
      </span>
    </p>
  );
}
