import { holdsVolume } from './volume-control';
import { describe, expect, it } from 'bun:test';

describe('holdsVolume', () => {
  it('is true for an element that stays at its level', async () => {
    expect(await holdsVolume(() => ({ volume: 1 }))).toBe(true);
  });

  it('is false when the level is put back a moment later', async () => {
    const locked = {
      level: 1,
      get volume() {
        return this.level;
      },
      set volume(value: number) {
        this.level = value;
        setTimeout(() => {
          this.level = 1;
        }, 0);
      },
    };
    expect(await holdsVolume(() => locked)).toBe(false);
  });
});
