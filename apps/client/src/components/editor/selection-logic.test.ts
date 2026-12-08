import { rangeBetween, toggleId, withIds } from './selection-logic';
import { describe, expect, it } from 'bun:test';

const order = ['a', 'b', 'c', 'd', 'e'];

describe('rangeBetween', () => {
  it('covers both ends whichever comes first', () => {
    expect(rangeBetween(order, 'b', 'd')).toEqual(['b', 'c', 'd']);
    expect(rangeBetween(order, 'd', 'b')).toEqual(['b', 'c', 'd']);
  });

  it('follows the order the list has now, not the order of the clicks', () => {
    const reordered = ['e', 'd', 'c', 'b', 'a'];
    expect(rangeBetween(reordered, 'b', 'd')).toEqual(['d', 'c', 'b']);
  });

  it('falls back to the clicked item when there is no anchor', () => {
    expect(rangeBetween(order, null, 'c')).toEqual(['c']);
  });

  it('falls back to the clicked item when the anchor left the list', () => {
    expect(rangeBetween(['a', 'b'], 'gone', 'b')).toEqual(['b']);
  });
});

describe('withIds', () => {
  it('adds a range after what was already selected without duplicates', () => {
    expect(withIds(['c', 'a'], ['a', 'b', 'c', 'd'])).toEqual(['c', 'a', 'b', 'd']);
  });
});

describe('toggleId', () => {
  it('adds then removes', () => {
    expect(toggleId(['a'], 'b')).toEqual(['a', 'b']);
    expect(toggleId(['a', 'b'], 'a')).toEqual(['b']);
  });
});
