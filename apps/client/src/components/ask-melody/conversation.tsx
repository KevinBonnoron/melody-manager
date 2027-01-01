import { EventType, type StreamChunk } from '@tanstack/ai/client';
import { type ChatFetcherInput, type ChatFetcherOptions, useChat } from '@tanstack/ai-react';
import { ArrowUp, ChartNoAxesColumn, Compass, ListMusic, Loader2, MessageSquarePlus, Search, ShieldOff, Sparkles } from 'lucide-react';
import { useId, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { HttpError } from 'universal-client';
import { z } from 'zod';
import { askMelodyClient } from '@/clients/ask-melody.client';
import { PromptField } from '@/components/atoms/prompt-field';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { DialogContent, DialogTitle } from '@/components/ui/dialog';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { snapshot } from '@/lib/player-state';
import { MelodyAnswer, MessageBubble } from './answer';
import { ChatSearchContext, useChatSearch } from './external-search';
import { type LibraryAccess, LibraryAccessButton } from './library-access';
import { PlayerTarget } from './player-action';
import { answer } from './response';
import { SearchActivity } from './search-activity';

function revealTurn(node: HTMLDivElement | null) {
  if (node?.parentElement) {
    node.parentElement.scrollTop = node.offsetTop - 20;
  }
}

interface Props {
  open: boolean;
  retryStatus?: () => void;
  revision: string;
  access: LibraryAccess;
  onAccessChange: (access: LibraryAccess) => void;
  onRevoke: () => void;
}

type RequestAccess = (signal: AbortSignal) => Promise<boolean>;

const localAnswer = answer.extend({ playerTrack: z.string() });

async function* askMelody(revision: string, context: { current: string | undefined }, playerTrack: string, shared: boolean, requestAccess: RequestAccess | undefined, { messages, threadId, runId }: ChatFetcherInput, { signal }: ChatFetcherOptions): AsyncGenerator<StreamChunk> {
  const prompt = messages[messages.length - 1]?.parts.find((part) => part.type === 'text')?.content;
  if (!prompt) {
    throw new Error('Missing prompt');
  }
  yield { type: EventType.RUN_STARTED, threadId, runId };
  const request = { revision, prompt, context: context.current };
  let reply = await askMelodyClient.ask({ ...request, libraryAccess: shared ? 'allow' : requestAccess ? 'ask' : 'off' }, signal);
  if ('requestLibraryAccess' in reply) {
    if (!requestAccess) {
      throw new Error('Unexpected access request');
    }
    const granted = await requestAccess(signal);
    signal.throwIfAborted();
    reply = await askMelodyClient.ask({ ...request, libraryAccess: granted ? 'allow' : 'off' }, signal);
    if ('requestLibraryAccess' in reply) {
      throw new Error('Repeated access request');
    }
  }
  for (const [index, result] of (reply.activity ?? []).entries()) {
    const toolCallId = `${runId}:search:${index}`;
    yield { type: EventType.TOOL_CALL_START, toolCallId, toolCallName: 'searchLibrary', parentMessageId: runId, metadata: { total: result.total } };
    yield { type: EventType.TOOL_CALL_ARGS, toolCallId, delta: JSON.stringify(result.search) };
    yield { type: EventType.TOOL_CALL_END, toolCallId, input: result.search };
    yield { type: EventType.TOOL_CALL_RESULT, toolCallId, messageId: `${toolCallId}:result`, content: String(result.total) };
  }
  signal.throwIfAborted();
  const object = localAnswer.parse({ blocks: reply.blocks, playerTrack });
  context.current = reply.context;
  yield { type: EventType.CUSTOM, name: 'structured-output.start', value: { messageId: runId } };
  yield { type: EventType.CUSTOM, name: 'structured-output.complete', value: { object, raw: JSON.stringify(object) } };
  yield { type: EventType.RUN_FINISHED, threadId, runId, finishReason: 'stop' };
}

const suggestions = [
  ['discover', Compass],
  ['insights', ChartNoAxesColumn],
  ['find', Search],
  ['mix', ListMusic],
] as const;

export default function Conversation({ open, retryStatus, revision, access, onAccessChange, onRevoke }: Props) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState('');
  const context = useRef<string | undefined>(undefined);
  const playerTrack = useRef('');
  const [expired, setExpired] = useState(false);
  const [pending, setPending] = useState<{ resolve: (granted: boolean) => void }>();
  const declined = useRef(false);
  const external = useChatSearch();
  const shared = useRef(access !== 'off');
  useLayoutEffect(() => {
    shared.current = access !== 'off';
  }, [access]);
  const input = useRef<HTMLTextAreaElement>(null);
  const requestAccess: RequestAccess = (signal) =>
    new Promise((resolve, reject) => {
      signal.throwIfAborted();
      const abort = () => {
        setPending(undefined);
        reject(signal.reason);
      };
      signal.addEventListener('abort', abort, { once: true });
      setPending({
        resolve: (granted) => {
          signal.removeEventListener('abort', abort);
          setPending(undefined);
          resolve(granted);
        },
      });
    });

  function decide(mode: LibraryAccess) {
    declined.current = mode === 'off';
    if (!declined.current) {
      onAccessChange(mode);
    }
    pending?.resolve(!declined.current);
  }

  const { messages, sendMessage, clear, reload, error, isLoading } = useChat({
    threadId: useId(),
    fetcher: (request, options) => askMelody(revision, context, playerTrack.current, shared.current, shared.current || declined.current ? undefined : requestAccess, request, options),
    outputSchema: localAnswer,
    queue: 'drop',
    onError: (cause) => {
      setExpired(cause instanceof HttpError && cause.status === 410);
      if (cause instanceof HttpError && (cause.status === 409 || cause.status === 503)) {
        onRevoke();
        window.dispatchEvent(new Event('ask-melody-settings'));
      }
    },
  });

  useLayoutEffect(() => {
    if (!open && messages.length === 0 && access === 'conversation') {
      onAccessChange('off');
    }
  }, [open, messages.length, access, onAccessChange]);

  function clearConversation() {
    context.current = undefined;
    setExpired(false);
    external.clear();
    clear();
  }

  function resetConversation() {
    setDraft('');
    declined.current = false;
    if (access === 'conversation') {
      onAccessChange('off');
    }
    clearConversation();
    input.current?.focus();
  }

  function send(suggestion?: string) {
    const prompt = suggestion ?? draft.trim();
    if (prompt && !isLoading) {
      if (!suggestion) {
        setDraft('');
      }
      playerTrack.current = snapshot().track;
      void sendMessage(prompt);
    }
  }

  return (
    <DialogContent
      aria-describedby={undefined}
      className="z-[200] flex h-dvh max-w-full flex-col gap-0 overflow-hidden rounded-none border-0 p-0 pt-[env(safe-area-inset-top)] sm:h-[min(76dvh,680px)] sm:max-w-[min(42rem,92vw)] sm:rounded-2xl sm:border"
      onOpenAutoFocus={(event) => {
        if (window.matchMedia('(pointer: fine)').matches) {
          event.preventDefault();
          input.current?.focus();
        }
      }}
    >
      <DialogTitle className="sr-only">Ask Melody</DialogTitle>
      <div className="flex shrink-0 items-center gap-1 border-b py-2.5 pr-11 pl-4 sm:gap-2 sm:pl-5">
        <span aria-hidden className="mr-auto flex items-center gap-2 font-semibold whitespace-nowrap">
          <Sparkles className="size-5 text-primary" /> Ask Melody
        </span>
        {messages.length > 0 && (
          <Button variant="outline" size="sm" aria-label={t('AskMelody.reset')} disabled={isLoading} onClick={resetConversation}>
            <MessageSquarePlus />
            <span className="hidden sm:inline">{t('AskMelody.reset')}</span>
            <span className="sm:hidden">{t('AskMelody.resetShort')}</span>
          </Button>
        )}
        <LibraryAccessButton
          value={access}
          disabled={isLoading}
          onChange={(mode) => {
            declined.current = mode === 'off';
            if (mode === 'off' && access !== 'off') {
              setDraft('');
              clearConversation();
            }
            onAccessChange(mode);
          }}
        />
        <AlertDialog>
          <Tooltip>
            <TooltipTrigger asChild>
              <AlertDialogTrigger asChild>
                <Button size="icon-sm" variant="ghost" className="text-muted-foreground" aria-label={t('AskMelody.disable')}>
                  <ShieldOff />
                </Button>
              </AlertDialogTrigger>
            </TooltipTrigger>
            <TooltipContent className="z-[260]">{t('AskMelody.disable')}</TooltipContent>
          </Tooltip>
          <AlertDialogContent className="sm:max-w-md">
            <AlertDialogHeader>
              <AlertDialogTitle>{t('AskMelody.withdrawTitle')}</AlertDialogTitle>
              <AlertDialogDescription>{t('AskMelody.withdrawDescription')}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
              <AlertDialogAction variant="destructive" onClick={onRevoke}>
                {t('AskMelody.disable')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
      <div
        className="relative min-h-0 flex-1 space-y-5 overflow-y-auto overscroll-contain p-5 [scrollbar-width:none] sm:px-7 [&::-webkit-scrollbar]:hidden"
        role="log"
        aria-label={t('AskMelody.discussion')}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: Keyboard users need to scroll the transcript independently of the composer.
        tabIndex={0}
        aria-live="polite"
      >
        {!messages.length && !isLoading && (
          <div className="mx-auto flex min-h-full max-w-md flex-col justify-center gap-3">
            <h2 className="text-xl font-semibold tracking-tight">{t('AskMelody.welcome')}</h2>
            <div className="-ml-2.5 flex flex-col items-start gap-1">
              {suggestions.map(([key, Icon]) => (
                <Button key={key} variant="ghost" size="sm" className="h-auto min-h-9 max-w-full justify-start gap-2.5 py-2 text-left font-normal whitespace-normal text-muted-foreground" onClick={() => send(t(`AskMelody.${key}`))}>
                  <Icon className="text-primary" />
                  {t(`AskMelody.${key}`)}
                </Button>
              ))}
            </div>
          </div>
        )}
        <ChatSearchContext value={external}>
          {messages.map((message) => (
            <div key={message.id} ref={!isLoading && message === messages[messages.length - 1] ? revealTurn : undefined} className="space-y-3">
              {message.parts.map((part) => {
                if (message.role === 'user' && part.type === 'text') {
                  return (
                    <MessageBubble key={part.type} user>
                      {part.content}
                    </MessageBubble>
                  );
                }
                if (part.type === 'tool-call' && part.name === 'searchLibrary' && part.input) {
                  const info = part.metadata;
                  if (info && typeof info === 'object' && 'total' in info && typeof info.total === 'number') {
                    return <SearchActivity key={part.id} search={part.input} total={info.total} />;
                  }
                }
                if (part.type === 'structured-output' && part.status === 'complete') {
                  return (
                    <PlayerTarget key={part.type} value={part.data.playerTrack}>
                      <MelodyAnswer blocks={part.data.blocks} />
                    </PlayerTarget>
                  );
                }
                return null;
              })}
            </div>
          ))}
        </ChatSearchContext>
        {pending ? (
          <div key="access" ref={revealTurn} className="max-w-lg space-y-3 rounded-2xl rounded-bl-sm bg-muted px-4 py-3">
            <p className="text-sm">{t('AskMelody.requestAccess')}</p>
            <p className="text-xs leading-relaxed text-muted-foreground">{t('AskMelody.librarySharing')}</p>
            <div className="flex flex-wrap gap-1.5 sm:gap-2 max-sm:[&>button]:px-2 max-sm:[&>button]:text-xs">
              <Button size="sm" onClick={() => decide('conversation')}>
                {t('AskMelody.accessConversation')}
              </Button>
              <Button size="sm" variant="outline" title={t('AskMelody.accessAlways')} onClick={() => decide('always')}>
                {t('AskMelody.alwaysShort')}
              </Button>
              <Button size="sm" variant="ghost" onClick={() => decide('off')}>
                {t('AskMelody.continuePrivate')}
              </Button>
            </div>
          </div>
        ) : (
          isLoading && (
            <div ref={revealTurn} className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="size-4 animate-spin" />
              {t('AskMelody.thinking')}
            </div>
          )
        )}
      </div>
      <form
        className="shrink-0 space-y-2 border-t px-3 pt-2.5 pb-[max(0.625rem,env(safe-area-inset-bottom))] sm:px-5"
        onSubmit={(event) => {
          event.preventDefault();
          void send();
        }}
      >
        {retryStatus && (
          <div role="alert" className="flex items-center justify-between gap-2 text-sm text-muted-foreground">
            {t('AskMelody.statusFailed')}
            <Button type="button" size="sm" variant="outline" onClick={retryStatus}>
              {t('AskMelody.retry')}
            </Button>
          </div>
        )}
        {error && (
          <div className="flex items-center justify-between gap-2">
            <p className="text-sm text-destructive" role="alert">
              {t(expired ? 'AskMelody.expired' : 'AskMelody.answerError')}
            </p>
            <Button type="button" size="sm" variant="outline" disabled={isLoading} onClick={expired ? resetConversation : () => void reload()}>
              {t(expired ? 'AskMelody.reset' : 'AskMelody.retry')}
            </Button>
          </div>
        )}
        <PromptField
          rows={1}
          ref={input}
          value={draft}
          maxLength={1000}
          readOnly={isLoading}
          onChange={(event) => setDraft(event.target.value)}
          aria-label={t('AskMelody.prompt')}
          placeholder={t(messages.length ? 'AskMelody.refine' : 'AskMelody.prompt')}
          action={
            <Button type="submit" size="icon-sm" className="rounded-full" disabled={!draft.trim() || isLoading} aria-label={t('AskMelody.send')}>
              <ArrowUp />
            </Button>
          }
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
              event.preventDefault();
              void send();
            }
          }}
        />
      </form>
    </DialogContent>
  );
}
