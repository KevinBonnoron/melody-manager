import { commonValue, genresResolved, moveItem, sameList, sameSet } from './field-values';
import { describe, expect, it } from 'bun:test';

describe('commonValue', () => {
  it('shares the value every record holds', () => {
    expect(commonValue([1999, 1999, 1999])).toEqual({ mixed: false, value: 1999 });
  });

  it('shares "empty" when no record has a value', () => {
    expect(commonValue([undefined, undefined])).toEqual({ mixed: false, value: undefined });
  });

  it('is mixed when only some records have a value', () => {
    expect(commonValue([1999, undefined])).toEqual({ mixed: true });
  });

  it('is mixed when the values differ', () => {
    expect(commonValue(['a', 'b', 'a'])).toEqual({ mixed: true });
  });

  it('has nothing to show for no records', () => {
    expect(commonValue([])).toEqual({ mixed: false, value: undefined });
  });

  it('compares lists with the given equality', () => {
    expect(
      commonValue(
        [
          ['a', 'b'],
          ['a', 'b'],
        ],
        sameList,
      ),
    ).toEqual({ mixed: false, value: ['a', 'b'] });
    expect(
      commonValue(
        [
          ['a', 'b'],
          ['b', 'a'],
        ],
        sameList,
      ),
    ).toEqual({ mixed: true });
    expect(
      commonValue(
        [
          ['a', 'b'],
          ['b', 'a'],
        ],
        sameSet,
      ),
    ).toEqual({ mixed: false, value: ['a', 'b'] });
  });
});

describe('sameSet', () => {
  it('ignores order but not membership', () => {
    expect(sameSet(['a', 'b'], ['b', 'a'])).toBe(true);
    expect(sameSet(['a', 'b'], ['a', 'c'])).toBe(false);
    expect(sameSet(['a'], ['a', 'b'])).toBe(false);
  });
});

describe('genresResolved', () => {
  const index = new Map([['g1', {}]]);

  it('holds when every referenced genre is indexed', () => {
    expect(genresResolved([{ genres: ['g1'] }, { genres: [] }, {}], index)).toBe(true);
  });

  it('fails while a referenced genre is missing from the index', () => {
    expect(genresResolved([{ genres: ['g1', 'g2'] }], index)).toBe(false);
    expect(genresResolved([{ genres: ['g1'] }], new Map())).toBe(false);
  });
});

describe('moveItem', () => {
  it('swaps an item with its neighbour', () => {
    expect(moveItem(['a', 'b', 'c'], 2, -1)).toEqual(['a', 'c', 'b']);
    expect(moveItem(['a', 'b', 'c'], 0, 1)).toEqual(['b', 'a', 'c']);
  });

  it('leaves the list alone at either end', () => {
    expect(moveItem(['a', 'b'], 0, -1)).toEqual(['a', 'b']);
    expect(moveItem(['a', 'b'], 1, 1)).toEqual(['a', 'b']);
  });
});
