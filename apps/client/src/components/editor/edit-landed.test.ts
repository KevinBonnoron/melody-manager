import { albumLanded, artistLanded, trackLanded } from './edit-landed';
import { describe, expect, it } from 'bun:test';

describe('albumLanded', () => {
  it('needs every submitted value, not just any update of the record', () => {
    const landed = albumLanded({ name: 'New', year: null });
    expect(landed({ id: 'a', name: 'Old', year: 0 })).toBe(false);
    expect(landed({ id: 'a', name: 'New', year: 1999 })).toBe(false);
    expect(landed({ id: 'a', name: 'New' })).toBe(true);
  });

  it('compares artists in order and the locked type', () => {
    expect(albumLanded({ artists: ['x', 'y'] })({ artists: ['y', 'x'] })).toBe(false);
    expect(albumLanded({ type: 'ep' })({ type: 'ep', typeLocked: false })).toBe(false);
    expect(albumLanded({ type: 'ep' })({ type: 'ep', typeLocked: true })).toBe(true);
    expect(albumLanded({ type: '' })({ type: 'ep', typeLocked: false })).toBe(true);
  });
});

describe('artistLanded', () => {
  it('treats a missing bio as empty', () => {
    expect(artistLanded({ bio: '' })({ name: 'A' })).toBe(true);
    expect(artistLanded({ bio: 'x' })({ name: 'A' })).toBe(false);
  });
});

describe('trackLanded', () => {
  it('checks the known genres and the cleared metadata', () => {
    const landed = trackLanded({ genres: ['Rock'], trackNumber: null, year: 2000 }, ['g1']);
    expect(landed({ genres: [], metadata: { year: 2000 } })).toBe(false);
    expect(landed({ genres: ['g1'], metadata: { trackNumber: 3, year: 2000 } })).toBe(false);
    expect(landed({ genres: ['g1'], metadata: { year: 2000 } })).toBe(true);
  });

  it('never lands on new genres, so the refetch confirms them', () => {
    expect(trackLanded({ genres: ['New'] }, undefined)({ genres: [] })).toBe(false);
    expect(trackLanded({ genres: ['New'] }, undefined)({ genres: ['g1'] })).toBe(false);
    expect(trackLanded({ title: 'T' }, undefined)({ title: 'T' })).toBe(true);
  });

  it('confirms a new album only by the id the response named', () => {
    const set = { album: { name: 'Fresh' } };
    expect(trackLanded(set, undefined)({ album: 'old' })).toBe(false);
    expect(trackLanded(set, undefined, () => undefined)({ album: undefined })).toBe(false);
    expect(trackLanded(set, undefined, () => 'new')({ album: 'old' })).toBe(false);
    expect(trackLanded(set, undefined, () => 'new')({ album: 'new' })).toBe(true);
  });

  it('compares an album move by id', () => {
    expect(trackLanded({ album: { albumId: 'b' } }, undefined)({ album: 'a' })).toBe(false);
    expect(trackLanded({ album: { albumId: 'b' } }, undefined)({ album: 'b' })).toBe(true);
  });
});
