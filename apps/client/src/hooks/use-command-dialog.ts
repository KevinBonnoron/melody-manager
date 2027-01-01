import { useCallback, useEffect, useState } from 'react';

const CLOSE_EVENT = 'command-dialog-request-close';
const OPEN_EVENT = 'command-dialog-request-open';

export function openCommandDialog(shortcutKey = 'f') {
  window.dispatchEvent(new CustomEvent(OPEN_EVENT, { detail: shortcutKey }));
}

export function useCommandDialog(shortcutKey?: string) {
  const [open, setOpen] = useState<boolean>();

  const handleOpenChange = useCallback((next: boolean) => {
    if (next) {
      window.dispatchEvent(new CustomEvent(CLOSE_EVENT));
    }
    setOpen(next);
  }, []);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handleClose = () => setOpen(false);
    window.addEventListener(CLOSE_EVENT, handleClose);
    return () => window.removeEventListener(CLOSE_EVENT, handleClose);
  }, [open]);

  useEffect(() => {
    if (!shortcutKey) {
      return;
    }

    const handleOpen = (e: Event) => {
      if (!open && (e as CustomEvent<string>).detail === shortcutKey) {
        handleOpenChange(true);
      }
    };
    const down = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing || e.altKey || e.shiftKey || e.ctrlKey === e.metaKey || e.key.toLowerCase() !== shortcutKey) {
        return;
      }
      if (e.target instanceof HTMLElement && e.target.isContentEditable) {
        return;
      }
      e.preventDefault();
      if (!e.repeat) {
        handleOpenChange(!open);
      }
    };
    window.addEventListener(OPEN_EVENT, handleOpen);
    document.addEventListener('keydown', down);
    return () => {
      window.removeEventListener(OPEN_EVENT, handleOpen);
      document.removeEventListener('keydown', down);
    };
  }, [shortcutKey, open, handleOpenChange]);

  return { open: open === true, hasOpened: open !== undefined, setOpen, handleOpenChange };
}
