import { Check, ChevronsUpDown, Loader2 } from 'lucide-react';
import { type KeyboardEvent, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { askMelodyClient } from '@/clients/ask-melody.client';
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group';
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover';

interface Props {
  id: string;
  value: string;
  baseUrl: string;
  apiKey?: string;
  onChange: (value: string) => void;
}

export function ModelCombobox({ id, value, baseUrl, apiKey, onChange }: Props) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const [anchor, setAnchor] = useState<HTMLDivElement | null>(null);
  const [query, setQuery] = useState<string>();
  const [models, setModels] = useState<string[] | 'error'>();
  const [active, setActive] = useState(-1);
  const open = !!baseUrl && query !== undefined;
  const listId = `${id}-list`;
  const matches = Array.isArray(models) ? (query ? models.filter((model) => model.toLowerCase().includes(query)) : models) : [];
  const expanded = open && matches.length > 0;
  const activeId = expanded && active >= 0 ? `${listId}-${active}` : undefined;

  useEffect(() => {
    if (!open) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    askMelodyClient.listModels({ enabled: true, baseUrl, apiKey }, signal).then(
      (result) => {
        if (!signal.aborted) {
          setModels(result.models);
        }
      },
      () => {
        if (!signal.aborted) {
          setModels('error');
        }
      },
    );
    return () => controller.abort();
  }, [open, baseUrl, apiKey]);

  useEffect(() => {
    if (activeId) {
      document.getElementById(activeId)?.scrollIntoView({ block: 'nearest' });
    }
  }, [activeId]);

  function close() {
    setQuery(undefined);
    setModels(undefined);
    setActive(-1);
  }

  function choose(model: string) {
    onChange(model);
    close();
  }

  function navigate(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || !baseUrl) {
      return;
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!open) {
        setQuery('');
      } else if (matches.length) {
        const last = matches.length - 1;
        setActive(event.key === 'ArrowDown' ? (active === last ? 0 : active + 1) : active <= 0 ? last : active - 1);
      }
    } else if (event.key === 'Enter' && open) {
      event.preventDefault();
      if (active >= 0) {
        choose(matches[active]);
      } else {
        close();
      }
    }
  }

  return (
    <Popover open={open} onOpenChange={(next) => !next && close()}>
      <PopoverAnchor asChild>
        <InputGroup ref={setAnchor}>
          <InputGroupInput
            ref={input}
            id={id}
            required
            role="combobox"
            aria-autocomplete="list"
            aria-expanded={expanded}
            aria-controls={expanded ? listId : undefined}
            aria-activedescendant={activeId}
            autoComplete="off"
            spellCheck={false}
            placeholder="qwen3:8b"
            value={value}
            onFocus={() => setQuery('')}
            onClick={() => !open && setQuery('')}
            onBlur={close}
            onKeyDown={navigate}
            onChange={(event) => {
              const next = event.target.value;
              setActive(-1);
              setQuery(next.trim().toLowerCase());
              onChange(next);
            }}
          />
          <InputGroupAddon align="inline-end">
            <InputGroupButton
              size="icon-sm"
              tabIndex={-1}
              aria-label={t('AskMelody.toggleModels')}
              disabled={!baseUrl}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => {
                input.current?.focus();
                if (open && !query) {
                  close();
                } else {
                  setActive(-1);
                  setQuery('');
                }
              }}
            >
              {open && !models ? <Loader2 className="animate-spin" /> : <ChevronsUpDown />}
            </InputGroupButton>
          </InputGroupAddon>
        </InputGroup>
      </PopoverAnchor>
      <PopoverContent
        container={anchor}
        side="top"
        id={listId}
        role={expanded ? 'listbox' : 'status'}
        aria-label={expanded ? t('AskMelody.model') : undefined}
        className="max-h-[min(14rem,var(--radix-popover-content-available-height))] w-(--radix-popover-trigger-width) overflow-y-auto overscroll-contain p-1"
        onOpenAutoFocus={(event) => event.preventDefault()}
        onCloseAutoFocus={(event) => event.preventDefault()}
        onInteractOutside={(event) => {
          if (anchor?.contains(event.target as Node)) {
            event.preventDefault();
          }
        }}
        onMouseDown={(event) => event.preventDefault()}
      >
        {!expanded && <p className="p-2 text-xs text-muted-foreground">{t(!models ? 'AskMelody.loadingModels' : models === 'error' ? 'AskMelody.modelsFailed' : models.length === 0 ? 'AskMelody.noModels' : 'AskMelody.manualModel')}</p>}
        {matches.map((model, index) => (
          <button type="button" role="option" key={model} id={`${listId}-${index}`} aria-selected={index === active} tabIndex={-1} className="flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-left text-sm wrap-anywhere hover:bg-accent aria-selected:bg-accent" onClick={() => choose(model)}>
            {model}
            {value === model && <Check className="size-4 shrink-0" />}
          </button>
        ))}
      </PopoverContent>
    </Popover>
  );
}
