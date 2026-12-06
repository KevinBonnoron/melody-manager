import { Plus, X } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { useGenresById } from '@/hooks/use-library-index';
import { PickerPopover } from './picker-popover';

interface Props {
  value: string[];
  onChange: (names: string[]) => void;
  mixed?: boolean;
  disabled?: boolean;
}

export function GenreMultiCombobox({ value, onChange, mixed, disabled }: Props) {
  const { t } = useTranslation();
  const genresById = useGenresById();
  const options = useMemo(
    () =>
      [...genresById.values()]
        .filter((genre) => !value.some((name) => name.toLowerCase() === genre.name.toLowerCase()))
        .map((genre) => ({ id: genre.id, label: genre.name }))
        .sort((a, b) => a.label.localeCompare(b.label)),
    [genresById, value],
  );
  const reserved = useMemo(() => [...[...genresById.values()].map((genre) => genre.name), ...value], [genresById, value]);

  return (
    <div className="space-y-2">
      {value.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {value.map((name) => (
            <Badge key={name} variant="secondary" className="gap-1 pr-1">
              {name}
              <button type="button" disabled={disabled} className="rounded-full p-0.5 hover:bg-foreground/10" aria-label={t('Editor.remove', { name })} onClick={() => onChange(value.filter((current) => current !== name))}>
                <X />
              </button>
            </Badge>
          ))}
        </div>
      ) : (
        <p className="text-sm text-muted-foreground">{mixed ? t('Editor.multipleValues') : t('Editor.noGenre')}</p>
      )}
      <PickerPopover
        options={options}
        onPick={(option) => !disabled && onChange([...value, option.label])}
        create={{ label: (name) => t('Editor.createGenre', { name }), onCreate: (name) => !disabled && onChange([...value, name]), reserved }}
        searchPlaceholder={t('Editor.searchGenres')}
        trigger={
          <Button type="button" variant="outline" size="sm" disabled={disabled}>
            <Plus />
            {t('Editor.addGenre')}
          </Button>
        }
      />
    </div>
  );
}
