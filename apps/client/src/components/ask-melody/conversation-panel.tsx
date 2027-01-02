import { ArrowUp, ChartNoAxesColumn, Compass, ListMusic, Search, Sparkles, X } from 'lucide-react';
import type { ReactNode, Ref } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { PromptField } from '@/components/atoms/prompt-field';
import { Button } from '@/components/ui/button';
import { DialogClose, DialogTitle } from '@/components/ui/dialog';

const suggestions = [
  ['discover', Compass],
  ['insights', ChartNoAxesColumn],
  ['find', Search],
  ['mix', ListMusic],
] as const;

interface PanelProps {
  panel: HTMLDivElement | null;
  transcript?: Ref<HTMLDivElement>;
  welcome?: boolean;
  send?: (suggestion: string) => void;
  controls?: ReactNode;
  composer?: ReactNode;
  children?: ReactNode;
}

export function ConversationPanel({ panel, transcript, welcome = true, send, controls, composer, children }: PanelProps) {
  const { t } = useTranslation();
  if (!panel) {
    return null;
  }
  const pending = !send;
  return createPortal(
    <>
      <div className="flex shrink-0 items-center gap-1 border-b py-2.5 pr-2 pl-4 sm:gap-2 sm:pl-5">
        <DialogTitle className="mr-auto flex h-8 min-w-0 items-center gap-2 text-base font-semibold">
          <Sparkles className="hidden size-5 shrink-0 text-primary min-[23rem]:block" />
          <span className="truncate">Ask Melody</span>
        </DialogTitle>
        {controls}
        <DialogClose asChild>
          <Button size="icon-sm" variant="ghost" className="text-muted-foreground" aria-label={t('common.close')}>
            <X />
          </Button>
        </DialogClose>
      </div>
      <div
        className={`relative min-h-0 flex-auto space-y-5 overflow-y-auto overscroll-contain p-5 [scrollbar-width:none] sm:px-7 [&::-webkit-scrollbar]:hidden ${welcome ? 'bg-linear-to-br from-primary/10 via-transparent to-transparent' : ''}`}
        ref={transcript}
        data-chat-active={welcome ? undefined : ''}
        role="log"
        aria-busy={pending}
        aria-label={t('AskMelody.discussion')}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users need to scroll the transcript independently of the composer.
        tabIndex={0}
        aria-live="polite"
      >
        {welcome && (
          <div className="flex flex-col gap-5 pt-3 pb-2">
            <h2 className="text-2xl font-semibold tracking-tight text-balance">{t('AskMelody.welcome')}</h2>
            <div className="-ml-2.5 flex flex-col items-start gap-1">
              {suggestions.map(([key, Icon]) => (
                <Button key={key} disabled={pending} variant="ghost" size="sm" className="h-auto max-w-full justify-start gap-3 px-2.5 py-1.5 text-left font-normal whitespace-normal motion-safe:transition-opacity" onClick={() => send?.(t(`AskMelody.${key}`))}>
                  <span className="grid size-8 shrink-0 place-items-center rounded-full bg-primary/10 text-[var(--ink-accent)]">
                    <Icon />
                  </span>
                  {t(`AskMelody.${key}`)}
                </Button>
              ))}
            </div>
          </div>
        )}
        {children}
      </div>
      <div className="shrink-0 space-y-2 border-t px-3 pt-2.5 pb-[max(0.625rem,env(safe-area-inset-bottom))] sm:px-5">
        {composer ?? (
          <PromptField
            rows={1}
            disabled
            aria-label={t('AskMelody.prompt')}
            placeholder={t('AskMelody.loading')}
            action={
              <Button size="icon-sm" className="rounded-full motion-safe:animate-pulse" disabled aria-label={t('AskMelody.send')}>
                <ArrowUp />
              </Button>
            }
          />
        )}
        <p className="px-2 text-xs text-muted-foreground">{t('AskMelody.disclaimer')}</p>
      </div>
    </>,
    panel,
  );
}
