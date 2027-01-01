import { Loader2, Sparkles } from 'lucide-react';
import { Component, lazy, type ReactNode, Suspense, useCallback, useEffect, useRef, useState } from 'react';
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
import type { LibraryAccess } from './library-access';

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

export function AskMelodyButton() {
  const user = useAuthUser();
  return <Assistant key={user.id} preference={`melody-manager-ask:v2:${config.server.url}:${user.id}`} admin={user.role === 'admin'} />;
}

function Assistant({ preference, admin }: { preference: string; admin: boolean }) {
  const { t } = useTranslation();
  const [consent, setConsent] = useState(() => readPreference(preference));
  const [status, setStatus] = useState<AskProvider>();
  const [refreshFailed, setRefreshFailed] = useState(false);
  const request = useRef<AbortController | null>(null);
  const { open, hasOpened, setOpen, handleOpenChange } = useCommandDialog(status?.configured ? 'i' : undefined);
  const { isNew } = useNewFeature('askMelody', status?.configured && open);
  const accessKey = `${preference}:library-search`;
  const [access, setAccess] = useState<{ revision: string | null; mode: LibraryAccess }>(() => ({ revision: readPreference(accessKey), mode: 'always' }));

  useEffect(() => {
    function sync(event: StorageEvent) {
      if (event.key === preference || event.key === accessKey || event.key === null) {
        setConsent(readPreference(preference));
        setAccess({ revision: readPreference(accessKey), mode: 'always' });
        setOpen(undefined);
      }
    }
    window.addEventListener('storage', sync);
    return () => window.removeEventListener('storage', sync);
  }, [preference, accessKey, setOpen]);

  const refresh = useCallback(() => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    askMelodyClient.status(controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) {
          setStatus(result);
          setRefreshFailed(false);
        }
      },
      () => {
        if (!controller.signal.aborted) {
          setRefreshFailed(true);
        }
      },
    );
  }, []);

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

  if (!status?.configured) {
    return admin && status ? <AskSettingsButton trigger /> : null;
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
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-md">
          <DialogHeader className="gap-3 text-left">
            <DialogTitle className="flex items-center gap-2">
              <Sparkles className="size-5 text-primary" /> Ask Melody
            </DialogTitle>
            <DialogDescription asChild>
              <div className="space-y-3 text-sm leading-relaxed">
                <p className="text-foreground">{t('AskMelody.intro')}</p>
                <p>{t('AskMelody.privacy')}</p>
              </div>
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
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
            <Suspense
              fallback={
                <DialogContent aria-describedby={undefined}>
                  <DialogTitle className="sr-only">Ask Melody</DialogTitle>
                  <Loader2 className="m-auto size-5 animate-spin text-muted-foreground" aria-label={t('AskMelody.thinking')} />
                </DialogContent>
              }
            >
              <Conversation
                open={open}
                retryStatus={refreshFailed ? refresh : undefined}
                revision={status.revision}
                access={access.revision === status.revision ? access.mode : 'off'}
                onAccessChange={(mode) => {
                  writePreference(accessKey, mode === 'always' ? status.revision : null);
                  setAccess({ revision: status.revision, mode });
                }}
                onRevoke={() => {
                  remember(null);
                  writePreference(accessKey, null);
                  setAccess({ revision: null, mode: 'off' });
                  setOpen(undefined);
                }}
              />
            </Suspense>
          </AssistantBoundary>
        )
      )}
    </Dialog>
  );
}
