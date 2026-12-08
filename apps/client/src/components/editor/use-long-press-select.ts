import { type MouseEvent, type PointerEvent, useEffect, useRef } from 'react';
import { inSelectionMode, type SelectionKind, selection } from './selection';

const LONG_PRESS_MS = 450;
const MOVE_TOLERANCE_PX = 10;

export function canSelect(): boolean {
  return document.documentElement.hasAttribute('data-can-select');
}

/** Touch only: a long press on an item starts a selection with it. */
export function useLongPressSelect(kind: SelectionKind, id: string) {
  const timer = useRef<number | undefined>(undefined);
  const pointer = useRef<number | undefined>(undefined);
  const origin = useRef({ x: 0, y: 0 });
  const fired = useRef(false);

  const cancel = () => {
    window.clearTimeout(timer.current);
    timer.current = undefined;
    pointer.current = undefined;
  };

  const release = (event: PointerEvent) => {
    if (event.pointerId === pointer.current) {
      cancel();
    }
  };

  useEffect(() => () => window.clearTimeout(timer.current), []);

  return {
    onPointerDown(event: PointerEvent) {
      fired.current = false;
      if (event.pointerType !== 'touch' || inSelectionMode() || !canSelect() || timer.current !== undefined) {
        return;
      }
      pointer.current = event.pointerId;
      origin.current = { x: event.clientX, y: event.clientY };
      timer.current = window.setTimeout(() => {
        timer.current = undefined;
        pointer.current = undefined;
        fired.current = true;
        navigator.vibrate?.(10);
        selection.begin(kind, id);
      }, LONG_PRESS_MS);
    },
    onPointerMove(event: PointerEvent) {
      if (event.pointerId === pointer.current && Math.hypot(event.clientX - origin.current.x, event.clientY - origin.current.y) > MOVE_TOLERANCE_PX) {
        cancel();
      }
    },
    onPointerUp: release,
    onPointerCancel: release,
    onContextMenu(event: MouseEvent) {
      if (timer.current !== undefined || fired.current) {
        event.preventDefault();
      }
    },
    /** Swallows the click that ends the long press, so it does not also open or play the item. Returns whether it did. */
    swallowClick(event: MouseEvent): boolean {
      if (!fired.current) {
        return false;
      }
      fired.current = false;
      event.preventDefault();
      event.stopPropagation();
      return true;
    },
  };
}
