import { inspector } from './inspector-store';
import { afterEach, describe, expect, it } from 'bun:test';

afterEach(() => inspector.close());

describe('discarding a draft whose inspector is gone', () => {
  it('lets a blocked navigation through and stops blocking', () => {
    inspector.open('track', ['a']);
    inspector.setDirty(2);
    const calls: string[] = [];
    inspector.blockNavigation({ proceed: () => calls.push('proceed'), reset: () => calls.push('reset') });

    inspector.discard();

    expect(calls).toEqual(['proceed']);
    expect(inspector.hasChanges()).toBe(false);
  });

  it('only clears the draft when no navigation is waiting', () => {
    inspector.open('album', ['a']);
    inspector.setDirty(1);

    inspector.discard();

    expect(inspector.hasChanges()).toBe(false);
  });
});
