import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useArtists } from '@/hooks/use-artists';
import { useArtistsById } from '@/hooks/use-library-index';
import { moveItem } from './field-values';
import { PickerPopover } from './picker-popover';

interface Props {
  value: string[];
  onChange: (ids: string[]) => void;
  mixed?: boolean;
}

/** Artists cannot be created here: the server has no endpoint for it. */
export function ArtistMultiCombobox({ value, onChange, mixed }: Props) {
  const { t } = useTranslation();
  const artistsById = useArtistsById();
  const { data: artists } = useArtists();
  const options = useMemo(
    () =>
      artists
        .filter((artist) => !value.includes(artist.id))
        .map((artist) => ({ id: artist.id, label: artist.name }))
        .sort((a, b) => a.label.localeCompare(b.label)),
    [artists, value],
  );

  return (
    <div className="space-y-2">
      {value.length > 0 ? (
        <ul className="space-y-1">
          {value.map((id, index) => {
            const name = artistsById.get(id)?.name ?? id;
            return (
              <li key={id} className="flex items-center gap-1 rounded-md border bg-card py-1 pl-2 pr-1">
                <span className="min-w-0 flex-1 truncate text-sm">{name}</span>
                {index === 0 && value.length > 1 && (
                  <Badge variant="secondary" className="text-[10px]">
                    {t('Editor.principalArtist')}
                  </Badge>
                )}
                <Button type="button" variant="ghost" size="icon-xs" aria-label={t('Editor.moveUp', { name })} disabled={index === 0} onClick={() => onChange(moveItem(value, index, -1))}>
                  <ArrowUp />
                </Button>
                <Button type="button" variant="ghost" size="icon-xs" aria-label={t('Editor.moveDown', { name })} disabled={index === value.length - 1} onClick={() => onChange(moveItem(value, index, 1))}>
                  <ArrowDown />
                </Button>
                <Button type="button" variant="ghost" size="icon-xs" aria-label={t('Editor.remove', { name })} onClick={() => onChange(value.filter((current) => current !== id))}>
                  <X />
                </Button>
              </li>
            );
          })}
        </ul>
      ) : (
        <p className="text-sm text-muted-foreground">{mixed ? t('Editor.multipleValues') : t('Editor.noArtist')}</p>
      )}
      <PickerPopover
        options={options}
        onPick={(option) => onChange([...value, option.id])}
        searchPlaceholder={t('Editor.searchArtists')}
        trigger={
          <Button type="button" variant="outline" size="sm">
            <Plus />
            {t('Editor.addArtist')}
          </Button>
        }
      />
    </div>
  );
}
