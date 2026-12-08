import { useTranslation } from 'react-i18next';
import { Checkbox } from '@/components/ui/checkbox';
import type { Track } from '@/shared';
import { SelectBox } from './select-mark';
import { inSelectionMode, selection, useSelection } from './selection';

export function TrackSelectCell({ track }: { track: Track }) {
  const { t } = useTranslation();
  return <SelectBox kind="track" id={track.id} label={t('Selection.select', { name: track.title })} />;
}

export function TrackSelectAllHeader({ ids }: { ids: readonly string[] }) {
  const { t } = useTranslation();
  const { kind, ids: selected } = useSelection();
  const inSelection = new Set(selected);
  const chosen = kind === 'track' ? ids.filter((id) => inSelection.has(id)).length : 0;
  const state = chosen === 0 ? false : chosen === ids.length ? true : 'indeterminate';

  return (
    <Checkbox
      checked={state}
      aria-label={t('Selection.selectAllTracks')}
      className="hidden place-items-center opacity-0 focus-visible:opacity-100 group-hover:opacity-100 pointer-fine:[[data-can-select]_&]:grid [[data-select-mode]_&]:grid [[data-select-mode]_&]:opacity-100"
      onCheckedChange={() => {
        if (!inSelectionMode()) {
          selection.beginAll('track');
        } else if (state === true) {
          selection.clear();
        } else {
          selection.selectAll('track');
        }
      }}
    />
  );
}
