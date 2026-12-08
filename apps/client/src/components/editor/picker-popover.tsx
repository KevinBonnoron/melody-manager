import { type ReactNode, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Command, CommandEmpty, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

export interface PickerOption {
  id: string;
  label: string;
  hint?: string;
  icon?: ReactNode;
}

// A library can hold thousands of artists: only the best matches are rendered, the rest on demand.
const PAGE = 50;

interface Props {
  trigger: ReactNode;
  options: readonly PickerOption[];
  onPick: (option: PickerOption) => void;
  /** `reserved` names cannot be created; compared case-insensitively. */
  create?: { label: (name: string) => string; onCreate: (name: string) => void; reserved?: readonly string[] };
  searchPlaceholder?: string;
}

export function PickerPopover({ trigger, options, onPick, create, searchPlaceholder }: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const typed = query.trim();
  const needle = typed.toLowerCase();
  const found = useMemo(() => (needle === '' ? options : options.filter((option) => `${option.label} ${option.hint ?? ''}`.toLowerCase().includes(needle))), [options, needle]);
  const matches = found.slice(0, limit);
  const canCreate = create !== undefined && typed !== '' && !(create.reserved ?? []).some((name) => name.trim().toLowerCase() === needle);

  const close = () => {
    setOpen(false);
    setQuery('');
    setLimit(PAGE);
  };

  return (
    <Popover
      modal
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) {
          setQuery('');
          setLimit(PAGE);
        }
      }}
    >
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent align="start" className="w-(--radix-popover-trigger-width) min-w-64 p-0">
        <Command shouldFilter={false}>
          <CommandInput
            value={query}
            onValueChange={(value) => {
              setQuery(value);
              setLimit(PAGE);
            }}
            placeholder={searchPlaceholder ?? t('Editor.search')}
          />
          <CommandList className="max-h-56">
            {matches.length === 0 && !canCreate && <CommandEmpty>{t('Editor.noMatch')}</CommandEmpty>}
            {matches.map((option) => (
              <CommandItem
                key={option.id}
                value={option.id}
                onSelect={() => {
                  onPick(option);
                  close();
                }}
              >
                {option.icon}
                <span className="truncate">{option.label}</span>
                {option.hint && <span className="ml-1 truncate text-xs text-muted-foreground">{option.hint}</span>}
              </CommandItem>
            ))}
            {found.length > matches.length && (
              <CommandItem value="show-more" onSelect={() => setLimit((current) => current + PAGE)}>
                <span className="truncate text-muted-foreground">{t('Editor.showMore', { count: found.length - matches.length })}</span>
              </CommandItem>
            )}
            {canCreate && (
              <CommandItem
                value="create-from-query"
                onSelect={() => {
                  create.onCreate(typed);
                  close();
                }}
              >
                <span className="truncate">{create.label(typed)}</span>
              </CommandItem>
            )}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
