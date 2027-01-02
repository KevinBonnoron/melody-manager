import { EventType, type StreamChunk } from '@tanstack/ai/client';
import { type ChatFetcherInput, type ChatFetcherOptions, useChat } from '@tanstack/ai-react';
import { ArrowUp, Loader2, MessageSquarePlus, ShieldOff } from 'lucide-react';
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { HttpError } from 'universal-client';
import { z } from 'zod';
import { askMelodyClient } from '@/clients/ask-melody.client';
import { PromptField } from '@/components/atoms/prompt-field';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { snapshot } from '@/lib/player-state';
import { MelodyAnswer, MessageBubble } from './answer';
import { ConversationPanel } from './conversation-panel';
import { ChatSearchContext, useChatSearch } from './external-search';
import { PlayerTarget } from './player-action';
import { answer } from './response';
import { SearchActivity } from './search-activity';

function revealTurn(node: HTMLDivElement | null) {
  if (node?.parentElement) {
    node.parentElement.scrollTop = node.offsetTop - 20;
  }
}

function retryDeadline(value: string | null) {
  if (!value) {
    return 0;
  }
  const now = Date.now();
  const deadline = /^\d+$/.test(value) ? now + Number(value) * 1000 : value.includes(':') ? Date.parse(value) : 0;
  return Number.isFinite(deadline) && deadline > now ? deadline : 0;
}

interface Props {
  panel: HTMLDivElement | null;
  open: boolean;
  retryStatus?: () => void;
  revision: string;
  onRevoke: () => void;
}

const localAnswer = answer.extend({ playerTrack: z.string() });

async function* askMelody(revision: string, context: { current: string | undefined }, playerTrack: string, { messages, threadId, runId }: ChatFetcherInput, { signal }: ChatFetcherOptions): AsyncGenerator<StreamChunk> {
  const prompt = messages[messages.length - 1]?.parts.find((part) => part.type === 'text')?.content;
  if (!prompt) {
    throw new Error('Missing prompt');
  }
  yield { type: EventType.RUN_STARTED, threadId, runId };
  const reply = await askMelodyClient.ask({ revision, prompt, context: context.current }, signal);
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

export default function Conversation({ panel, open, retryStatus, revision, onRevoke }: Props) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState('');
  const context = useRef<string | undefined>(undefined);
  const playerTrack = useRef('');
  const [failureStatus, setFailureStatus] = useState<number>();
  const [retryAt, setRetryAt] = useState(0);
  const expired = failureStatus === 410;
  const external = useChatSearch();
  const input = useRef<HTMLTextAreaElement>(null);

  const { messages, sendMessage, clear, reload, error, isLoading } = useChat({
    threadId: useId(),
    fetcher: (request, options) => askMelody(revision, context, playerTrack.current, request, options),
    outputSchema: localAnswer,
    queue: 'drop',
    onError: (cause) => {
      const status = cause instanceof HttpError ? cause.status : undefined;
      setFailureStatus(status);
      setRetryAt(cause instanceof HttpError && status === 429 ? retryDeadline(cause.headers.get('Retry-After')) : 0);
      if (status === 409 || status === 503) {
        onRevoke();
        window.dispatchEvent(new Event('ask-melody-settings'));
      }
    },
  });

  useEffect(() => {
    if (!retryAt) {
      return;
    }
    let timer: number;
    function waitForRetry() {
      const remaining = retryAt - Date.now();
      if (remaining > 0) {
        timer = window.setTimeout(waitForRetry, Math.min(remaining, 2_147_483_647));
      } else {
        setRetryAt(0);
      }
    }
    waitForRetry();
    return () => clearTimeout(timer);
  }, [retryAt]);

  const retryDisabled = isLoading || retryAt !== 0;
  function retry() {
    if (!retryDisabled) {
      void reload();
    }
  }

  function resetConversation() {
    context.current = undefined;
    setFailureStatus(undefined);
    setRetryAt(0);
    setDraft('');
    external.clear();
    clear();
    input.current?.focus();
  }

  const welcome = !messages.length && !isLoading;
  const transcript = useRef<HTMLDivElement>(null);
  const welcomeHeight = useRef<number | null>(null);

  useLayoutEffect(() => {
    const field = input.current;
    if (!open || !panel || !field) {
      return;
    }
    if (window.matchMedia('(pointer: fine)').matches) {
      field.focus();
    }
    field.setSelectionRange(field.value.length, field.value.length);
  }, [open, panel]);

  useLayoutEffect(() => {
    const from = welcomeHeight.current;
    welcomeHeight.current = null;
    if (!open || welcome || from === null || !panel) {
      return;
    }
    const to = panel.offsetHeight;
    const resize = from !== to ? panel.animate({ height: [`${from}px`, `${to}px`] }, { duration: 280, easing: 'cubic-bezier(0.2, 0, 0, 1)' }) : undefined;
    const enter = transcript.current?.animate({ opacity: [0, 1], transform: ['translateY(8px)', 'none'] }, { duration: 220, easing: 'ease-out' });
    return () => {
      resize?.cancel();
      enter?.cancel();
    };
  }, [open, panel, welcome]);

  function send(suggestion?: string) {
    const prompt = suggestion ?? draft.trim();
    if (prompt && !isLoading) {
      if (welcome && panel && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
        welcomeHeight.current = panel.offsetHeight;
      }
      if (!suggestion) {
        setDraft('');
      }
      playerTrack.current = snapshot().track;
      void sendMessage(prompt);
    }
  }

  return (
    <ConversationPanel
      panel={panel}
      transcript={transcript}
      welcome={welcome}
      send={send}
      controls={
        <>
          {messages.length > 0 && (
            <Button variant="outline" size="sm" aria-label={t('AskMelody.reset')} disabled={isLoading} onClick={resetConversation}>
              <MessageSquarePlus />
              <span className="hidden sm:inline">{t('AskMelody.reset')}</span>
              <span className="sm:hidden">{t('AskMelody.resetShort')}</span>
            </Button>
          )}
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
        </>
      }
      composer={
        <form
          className="space-y-2"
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
                {t(expired ? 'AskMelody.expired' : failureStatus === 429 ? 'AskMelody.busy' : 'AskMelody.answerError')}
              </p>
              <Button type="button" size="sm" variant="outline" disabled={retryDisabled} onClick={expired ? resetConversation : retry}>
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
            placeholder={t(messages.length ? 'AskMelody.refine' : 'AskMelody.example')}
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
      }
    >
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
      {isLoading && (
        <div ref={revealTurn} className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="size-4 animate-spin" />
          {t('AskMelody.thinking')}
        </div>
      )}
    </ConversationPanel>
  );
}
