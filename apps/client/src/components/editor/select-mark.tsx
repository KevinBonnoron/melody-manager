import { CheckIcon } from 'lucide-react';
import { cn } from '@/lib/utils';
import { inSelectionMode, type SelectionKind, selection, useIsSelected, useSelectionOrder } from './selection';

interface Props {
  kind: SelectionKind;
  id: string;
  className?: string;
}

/**
 * The checkbox of a selectable card or row. One plain element in and out of edit mode, shown by page-wide CSS flags (see
 * EditorHost): entering the mode restyles every box without re-rendering any. Outside the mode it appears on hover for
 * admins on a mouse and starts a selection.
 */
export function SelectBox({ kind, id, label, className }: Props & { label: string }) {
  const selected = useIsSelected(kind, id);
  const order = useSelectionOrder();
  return (
    // biome-ignore lint/a11y/useSemanticElements: a styled button, as the Radix checkbox is, so table cells treat it as a checkbox
    <button
      type="button"
      role="checkbox"
      aria-checked={selected}
      aria-label={label}
      data-checked={selected || undefined}
      className={cn(
        'hidden size-4 shrink-0 place-items-center rounded-[4px] border border-foreground/60 bg-background/80 text-primary-foreground opacity-0 outline-none hover:border-primary focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring group-hover:opacity-100 data-[checked]:border-primary data-[checked]:bg-primary pointer-fine:[[data-can-select]_&]:grid [[data-select-mode]_&]:grid [[data-select-mode]_&]:opacity-100',
        className,
      )}
      onClick={(event) => {
        event.preventDefault();
        event.stopPropagation();
        if (inSelectionMode()) {
          selection.pick(kind, id, order, event.shiftKey);
        } else {
          selection.begin(kind, id);
        }
      }}
    >
      {selected && <CheckIcon className="size-3.5" />}
    </button>
  );
}

export function SelectRing({ kind, id, className }: Props) {
  const selected = useIsSelected(kind, id);
  if (!selected) {
    return null;
  }
  return <span aria-hidden="true" className={cn('pointer-events-none absolute inset-0 rounded-[inherit] ring-2 ring-primary', className)} />;
}
