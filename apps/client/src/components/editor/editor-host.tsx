import { useBlocker, useLocation } from '@tanstack/react-router';
import { useEffect } from 'react';
import { useAuthUser } from '@/hooks/use-auth-user';
import { inspector } from './inspector-store';
import { MetadataInspector } from './metadata-inspector';
import { selection, useSelectionMode } from './selection';
import { SelectionBar } from './selection-bar';

export function EditorHost() {
  const isAdmin = useAuthUser().role === 'admin';
  const { href } = useLocation();
  const mode = useSelectionMode();

  // Page-wide flags so selection affordances restyle cards and rows without re-rendering them.
  useEffect(() => {
    document.documentElement.toggleAttribute('data-select-mode', mode);
    return () => document.documentElement.removeAttribute('data-select-mode');
  }, [mode]);

  useEffect(() => {
    document.documentElement.toggleAttribute('data-can-select', isAdmin);
    return () => document.documentElement.removeAttribute('data-can-select');
  }, [isAdmin]);

  const blocker = useBlocker({ shouldBlockFn: inspector.hasChanges, enableBeforeUnload: inspector.hasChanges, withResolver: true });
  useEffect(() => {
    if (blocker.status === 'blocked') {
      inspector.blockNavigation({ proceed: blocker.proceed, reset: blocker.reset });
    }
  }, [blocker]);

  // Without the inspector nothing could answer the discard dialog, so the draft goes and any blocked navigation proceeds.
  useEffect(() => {
    if (!isAdmin) {
      inspector.discard();
    }
  }, [isAdmin]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: href is the signal, nothing reads it
  useEffect(() => {
    selection.exitMode();
    inspector.close();
  }, [href]);

  useEffect(() => {
    if (!isAdmin) {
      return;
    }

    const onKeyDown = (event: KeyboardEvent) => {
      const { mode, ids } = selection.get();
      const target = event.target instanceof Element ? event.target : null;
      const busy = target?.closest('input, textarea, select, [contenteditable="true"]') || document.querySelector('[role="dialog"], [role="alertdialog"], [role="menu"], [data-radix-popper-content-wrapper]');
      if (!mode || busy) {
        return;
      }

      if (event.key === 'Escape') {
        if (ids.length > 0) {
          selection.clear();
        } else {
          selection.exitMode();
        }
      } else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
        event.preventDefault();
        selection.selectAll();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [isAdmin]);

  if (!isAdmin) {
    return null;
  }

  return (
    <>
      <SelectionBar />
      <MetadataInspector />
    </>
  );
}
