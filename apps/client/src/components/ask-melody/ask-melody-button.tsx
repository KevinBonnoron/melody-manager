import { Sparkles } from 'lucide-react';
import { Component, type ComponentProps, lazy, type ReactNode, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type AskProvider, askMelodyClient } from '@/clients/ask-melody.client';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from '@/components/ui/dialog';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useCommandDialog } from '@/hooks/use-command-dialog';
import { config } from '@/lib/config';
import { readPreference, writePreference } from '@/lib/preference-cache';
import { getModifierKey } from '@/lib/utils';
import { AskSettingsButton } from './ask-settings-button';
import { ConversationPanel } from './conversation-panel';

const Conversation = lazy(() => import('./conversation'));

class AssistantBoundary extends Component<{ children: ReactNode; fallback: ReactNode }> {
  public state = { failed: false };

  public static getDerivedStateFromError() {
    return { failed: true };
  }

  public render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

function ConversationDialog(props: Omit<ComponentProps<typeof Conversation>, 'panel'>) {
  const [panel, setPanel] = useState<HTMLDivElement | null>(null);
  return (
    <>
      <DialogContent
        ref={setPanel}
        showCloseButton={false}
        aria-describedby={undefined}
        className="z-[200] flex h-dvh max-w-full flex-col gap-0 overflow-hidden rounded-none border-0 p-0 pt-[env(safe-area-inset-top)] motion-safe:data-[state=open]:slide-in-from-bottom-3 motion-safe:data-[state=open]:duration-300 motion-safe:data-[state=open]:ease-out motion-reduce:animate-none! sm:h-auto sm:max-h-[85dvh] sm:max-w-[min(42rem,92vw)] sm:rounded-2xl sm:border sm:has-[[data-chat-active]]:h-[min(76dvh,680px)]"
        onOpenAutoFocus={(event) => {
          if (window.matchMedia('(pointer: fine)').matches) {
            event.preventDefault();
          }
        }}
      />
      {/* The session outlives the Radix portal so closing the dialog keeps drafts and in-flight replies. */}
      <Suspense fallback={<ConversationPanel panel={panel} />}>
        <Conversation {...props} panel={panel} />
      </Suspense>
    </>
  );
}

export function AskMelodyButton() {
  const user = useAuthUser();
  return <Assistant key={user.id} preference={`melody-manager-ask:v3:${config.server.url}:${user.id}`} admin={user.role === 'admin'} />;
}

function Assistant({ preference, admin }: { preference: string; admin: boolean }) {
  const { t } = useTranslation();
  const [consent, setConsent] = useState(() => readPreference(preference));
  const [status, setStatus] = useState<AskProvider>();
  const [configuring, setConfiguring] = useState(false);
  const [refreshFailed, setRefreshFailed] = useState(false);
  const request = useRef<AbortController | null>(null);
  const { open, hasOpened, setOpen, handleOpenChange } = useCommandDialog(status?.configured && !configuring ? 'i' : undefined);
  const { isNew } = useNewFeature('askMelody', status?.configured && open);

  useEffect(() => {
    function sync(event: StorageEvent) {
      if (event.key === preference || event.key === null) {
        setConsent(readPreference(preference));
        setOpen(undefined);
      }
    }
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [preference, setOpen]);

  const refresh = useCallback(() => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    askMelodyClient.status(controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) {
          setStatus(result);
          setRefreshFailed(false);
          if (!result.configured) {
            setOpen(undefined);
          }
        }
      },
      () => {
        if (!controller.signal.aborted) {
          setRefreshFailed(true);
        }
      },
    );
  }, [setOpen]);

  useEffect(() => {
    refresh();
    window.addEventListener('focus', refresh);
    window.addEventListener('ask-melody-settings', refresh);
    return () => {
      request.current?.abort();
      window.removeEventListener('focus', refresh);
      window.removeEventListener('ask-melody-settings', refresh);
    };
  }, [refresh]);

  function remember(value: string | null) {
    writePreference(preference, value);
    setConsent(value);
  }

  if (!status?.configured || configuring) {
    return admin && status && (!status.revision || configuring) ? <AskSettingsButton trigger onOpenChange={setConfiguring} /> : null;
  }

  const agreed = consent === status.revision;
  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger asChild>
        <Button
          size="icon"
          variant="outline"
          className="relative border-primary/30 bg-primary/10 text-primary hover:bg-primary/20 dark:bg-primary/10 dark:hover:bg-primary/20"
          title={`Ask Melody (${getModifierKey('i')})`}
          aria-label="Ask Melody"
          aria-description={isNew ? t('common.new') : undefined}
          aria-keyshortcuts="Control+I Meta+I"
        >
          <Sparkles className="size-4" />
          {isNew && <NewBadge dot />}
        </Button>
      </DialogTrigger>
      {!agreed ? (
        <DialogContent className="flex max-h-[90dvh] flex-col sm:max-w-md">
          <DialogHeader className="min-h-0 gap-3 text-left">
            <DialogTitle className="flex items-center gap-2">
              <Sparkles className="size-5 text-primary" /> Ask Melody
            </DialogTitle>
            <DialogDescription asChild>
              <div className="space-y-3 overflow-y-auto overscroll-contain text-sm leading-relaxed">
                <p className="text-foreground">{t('AskMelody.intro')}</p>
                <p>{t('AskMelody.privacy')}</p>
                <p>{t('AskMelody.librarySharing')}</p>
              </div>
            </DialogDescription>
          </DialogHeader>
          <DialogFooter className="shrink-0 flex-row flex-wrap justify-end">
            <DialogClose asChild>
              <Button variant="ghost">{t('AskMelody.later')}</Button>
            </DialogClose>
            <Button onClick={() => remember(status.revision)}>{t('AskMelody.enable')}</Button>
          </DialogFooter>
        </DialogContent>
      ) : (
        hasOpened && (
          <AssistantBoundary
            key={status.revision}
            fallback={
              <DialogContent aria-describedby={undefined}>
                <DialogTitle>Ask Melody</DialogTitle>
                <p role="alert" className="text-sm">
                  {t('AskMelody.loadError')}
                </p>
              </DialogContent>
            }
          >
            <ConversationDialog
              open={open}
              retryStatus={refreshFailed ? refresh : undefined}
              revision={status.revision}
              onRevoke={() => {
                remember(null);
                setOpen(undefined);
              }}
            />
          </AssistantBoundary>
        )
      )}
    </Dialog>
  );
}
