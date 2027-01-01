import { Check, Library } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

export type LibraryAccess = 'off' | 'conversation' | 'always';

const labels = {
  off: 'AskMelody.libraryOff',
  conversation: 'AskMelody.libraryTemporary',
  always: 'AskMelody.libraryAlways',
} as const;

const choices = [
  ['off', 'AskMelody.accessOff'],
  ['conversation', 'AskMelody.accessConversation'],
  ['always', 'AskMelody.accessAlways'],
] as const;

export function LibraryAccessButton({ value, onChange, disabled }: { value: LibraryAccess; onChange: (value: LibraryAccess) => void; disabled: boolean }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const id = useId();
  const label = t(labels[value]);
  const active = value !== 'off';

  return (
    <Popover modal open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button size="icon-sm" variant="ghost" disabled={disabled} aria-label={label} title={label} data-active={active} className="relative text-muted-foreground data-[active=true]:bg-primary/10 data-[active=true]:text-primary">
          <Library aria-hidden />
          {active && <span aria-hidden className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-primary" />}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" collisionPadding={8} aria-labelledby={id} aria-describedby={`${id}-description`} className="z-[260] max-h-(--radix-popover-content-available-height) w-[min(21rem,92vw)] overflow-y-auto p-2">
        <h3 id={id} className="px-2 pt-1 text-sm font-medium">
          {t('AskMelody.libraryAccess')}
        </h3>
        <div id={`${id}-description`} className="space-y-1.5 px-2 py-2 text-xs leading-relaxed text-muted-foreground">
          <p>{t('AskMelody.librarySharing')}</p>
          <p>{t('AskMelody.withdrawHint')}</p>
        </div>
        {choices.map(([choice, key]) => (
          <Button
            key={choice}
            variant="ghost"
            size="sm"
            disabled={disabled}
            aria-pressed={value === choice}
            className="h-auto min-h-8 w-full justify-between py-1.5 text-left whitespace-normal aria-pressed:bg-primary/10 aria-pressed:text-primary"
            onClick={() => {
              onChange(choice);
              setOpen(false);
            }}
          >
            {t(key)}
            {value === choice && <Check aria-hidden />}
          </Button>
        ))}
      </PopoverContent>
    </Popover>
  );
}
