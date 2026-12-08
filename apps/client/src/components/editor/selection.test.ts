import { selection } from './selection';
import { afterEach, describe, expect, it } from 'bun:test';

afterEach(() => selection.exitMode());

describe('selection mode', () => {
  it('ends with the last item when it was started by picking one', () => {
    selection.begin('track', 'a');
    selection.toggle('track', 'b');
    selection.toggle('track', 'a');
    expect(selection.get().mode).toBe(true);
    selection.toggle('track', 'b');
    expect(selection.get().mode).toBe(false);
  });

  it('stays on with nothing selected when it was entered from the menu', () => {
    selection.enterMode();
    selection.toggle('album', 'x');
    selection.clear();
    expect(selection.get().mode).toBe(true);
  });

  it('starting from an item while in the mode keeps the current selection', () => {
    selection.enterMode();
    selection.toggle('album', 'x');
    selection.begin('album', 'y');
    expect(selection.get().ids).toEqual(['x']);
  });

  it('select-all outside the mode starts a selection that ends once emptied', () => {
    selection.setScope('page', 'track', ['a', 'b']);
    selection.beginAll('track');
    expect(selection.get()).toMatchObject({ mode: true, ids: ['a', 'b'] });
    selection.clear();
    expect(selection.get().mode).toBe(false);
    selection.removeScope('page');
  });
});
