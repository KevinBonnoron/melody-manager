import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import type { PickerOption } from './picker-popover';
import { describe, expect, it, mock } from 'bun:test';

type PickerProps = { onPick: (option: PickerOption) => void; create: { onCreate: (name: string) => void } };

// Stands in for the popover so the callbacks the combobox hands it can be called directly.
let picker: PickerProps | undefined;
function PickerProbe(props: PickerProps) {
  picker = props;
  return null;
}
mock.module('./picker-popover', () => ({ PickerPopover: PickerProbe }));
// Keeps the app's real collections, and their PocketBase client, out of this test.
mock.module('@/hooks/use-library-index', () => ({ useGenresById: () => new Map() }));
mock.module('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

// Dynamic: static imports are hoisted above `mock.module`, which must be in place first.
const { GenreMultiCombobox } = await import('./genre-multi-combobox');

function render(disabled: boolean) {
  const changes: string[][] = [];
  renderToStaticMarkup(createElement(GenreMultiCombobox, { value: ['Rock'], disabled, onChange: (names) => changes.push(names) }));
  return { picker: picker as PickerProps, changes };
}

describe('GenreMultiCombobox', () => {
  it('adds a picked or created genre while enabled', () => {
    const { picker, changes } = render(false);
    picker.onPick({ id: 'g', label: 'Jazz' });
    picker.create.onCreate('Folk');
    expect(changes).toEqual([
      ['Rock', 'Jazz'],
      ['Rock', 'Folk'],
    ]);
  });

  it('changes nothing while disabled', () => {
    const { picker, changes } = render(true);
    picker.onPick({ id: 'g', label: 'Jazz' });
    picker.create.onCreate('Folk');
    expect(changes).toEqual([]);
  });
});
