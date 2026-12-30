import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { SelectBox, SelectRing } from '@/components/editor/select-mark';
import { inSelectionMode, selection, useSelectionOrder } from '@/components/editor/selection';
import { useLongPressSelect } from '@/components/editor/use-long-press-select';

interface Props {
  kind: 'album' | 'artist';
  id: string;
  name: string;
  children: ReactNode;
}

export function SelectableCard({ kind, id, name, children }: Props) {
  const { t } = useTranslation();
  const order = useSelectionOrder();
  const { swallowClick, ...longPress } = useLongPressSelect(kind, id);
  return (
    <div
      data-kind={kind}
      className="media-selectable group relative min-w-0 rounded-xl pointer-coarse:select-none [-webkit-touch-callout:none]"
      {...longPress}
      onClickCapture={(event) => {
        if (swallowClick(event)) {
          return;
        }
        if (inSelectionMode()) {
          event.preventDefault();
          event.stopPropagation();
          selection.pick(kind, id, order, event.shiftKey);
        }
      }}
    >
      {children}
      <SelectBox kind={kind} id={id} label={t('Selection.select', { name })} className="media-select absolute top-2 left-2 z-10 size-5" />
      <SelectRing kind={kind} id={id} className="media-selected z-10 ring-inset" />
    </div>
  );
}
