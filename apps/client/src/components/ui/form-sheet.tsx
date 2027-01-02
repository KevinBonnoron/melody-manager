import { type RouterHistory, useRouter } from '@tanstack/react-router';
import { type ReactNode, type SubmitEvent, useContext, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from './alert-dialog';
import { Button } from './button';
import { DialogPageContext } from './dialog';
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from './sheet';

interface Props {
  title: string;
  description?: string;
  children: ReactNode;
  dirty: boolean;
  valid?: boolean;
  allowPristine?: boolean;
  elevated?: boolean;
  submitLabel?: string;
  submitAction?: ReactNode;
  savingLabel?: string;
  onSubmit: () => void | Promise<void>;
  onClose: () => void;
  discardRequest?: { proceed: () => void; reset: () => void };
}

export function FormSheet({ title, description, children, dirty, valid = true, allowPristine = false, elevated, submitLabel, submitAction, savingLabel, onSubmit, onClose, discardRequest }: Props) {
  const { t } = useTranslation();
  const inDialog = useContext(DialogPageContext);
  const layer = elevated || inDialog ? 'z-[200]' : undefined;
  const [confirming, setConfirming] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const history: RouterHistory = useRouter().history;
  const navigation = useRef<{ proceed: () => void; reset?: () => void } | undefined>(undefined);
  const guarded = dirty || saving;
  const canSubmit = submitAction === undefined && valid && (dirty || allowPristine) && !saving;

  useEffect(() => {
    if (!guarded) {
      return;
    }
    const unblock = history.block({
      enableBeforeUnload: true,
      blockerFn: ({ action, currentLocation, nextLocation }) => {
        if (navigation.current) {
          return true;
        }
        setConfirming(true);
        if (action === 'PUSH' || action === 'REPLACE') {
          return new Promise<boolean>((resolve) => {
            navigation.current = { proceed: () => resolve(false), reset: () => resolve(true) };
          });
        }
        // A pop already moved the browser. Roll it back now and replay only the first traversal on discard.
        const delta = nextLocation.state.__TSR_index - currentLocation.state.__TSR_index;
        navigation.current = { proceed: () => history.go(delta) };
        return true;
      },
    });
    return () => {
      unblock();
      navigation.current?.reset?.();
      navigation.current = undefined;
    };
  }, [guarded, history]);

  const requestClose = () => {
    if (saving) {
      return;
    }
    if (dirty) {
      setConfirming(true);
    } else {
      onClose();
    }
  };

  const close = () => {
    const pending = navigation.current;
    navigation.current = undefined;
    onClose();
    pending?.proceed();
  };

  const discard = () => {
    if (!navigation.current && discardRequest) {
      discardRequest.proceed();
      return;
    }
    close();
  };

  const submit = async (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault();
    event.stopPropagation();
    if (!canSubmit) {
      return;
    }
    setSaving(true);
    setError(undefined);
    try {
      await onSubmit();
    } catch (cause) {
      setError(cause instanceof Error && cause.message ? cause.message : t('Editor.saveError'));
      setSaving(false);
      return;
    }
    close();
  };

  return (
    <>
      <Sheet open onOpenChange={(open) => !open && requestClose()}>
        <SheetContent
          className={`w-full gap-0 sm:max-w-md ${layer ?? ''}`}
          overlayClassName={layer}
          {...(!description && { 'aria-describedby': undefined })}
        >
          <SheetHeader className="shrink-0 border-b px-5 py-5 pr-12">
            <SheetTitle className="truncate text-lg">{title}</SheetTitle>
            {description && <SheetDescription>{description}</SheetDescription>}
          </SheetHeader>
          <form className="flex min-h-0 flex-1 flex-col" onSubmit={submit} onChange={() => setError(undefined)} aria-busy={saving}>
            <fieldset disabled={saving} className="min-h-0 min-w-0 flex-1 space-y-5 overflow-y-auto overscroll-contain p-5">
              {children}
            </fieldset>
            {error && <p role="alert" className="px-5 pb-3 text-sm text-destructive">{error}</p>}
            <SheetFooter className="shrink-0 flex-row flex-wrap justify-end border-t px-5 pb-[max(1rem,env(safe-area-inset-bottom))]">
              <Button type="button" variant="outline" disabled={saving} onClick={requestClose}>
                {t('common.cancel')}
              </Button>
              {submitAction !== undefined ? submitAction : (
                <Button type="submit" disabled={!canSubmit}>
                  {saving ? (savingLabel ?? t('Editor.saving')) : (submitLabel ?? t('Editor.save'))}
                </Button>
              )}
            </SheetFooter>
          </form>
        </SheetContent>
      </Sheet>
      <AlertDialog
        open={!saving && (confirming || !!discardRequest)}
        onOpenChange={(open) => {
          if (!open) {
            setConfirming(false);
            (navigation.current ?? discardRequest)?.reset?.();
            navigation.current = undefined;
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Editor.discardTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('Editor.discardDescription')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('Editor.keepEditing')}</AlertDialogCancel>
            <Button type="button" variant="destructive" onClick={discard}>
              {t('Editor.discard')}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
