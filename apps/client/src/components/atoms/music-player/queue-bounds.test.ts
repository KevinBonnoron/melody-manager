import { queueBounds } from './queue-bounds';
import { expect, test } from 'bun:test';

const shuffled = { list: ['a', 'b', 'c'], order: [2, 0, 1] };

test('manual navigation follows playback order even when repeating one song', () => {
  expect(queueBounds({ ...shuffled, index: 1, track: 'a', repeat: 'one' })).toEqual({ previous: 'c', next: 'b' });
  expect(queueBounds({ ...shuffled, index: 0, track: 'c', repeat: 'none' }).previous).toBeUndefined();
  expect(queueBounds({ ...shuffled, index: 2, track: 'b', repeat: 'one' }).next).toBeUndefined();
});

test('repeat all wraps in either direction but cannot invent an empty queue destination', () => {
  expect(queueBounds({ ...shuffled, index: 0, track: 'c', repeat: 'all' }).previous).toBe('b');
  expect(queueBounds({ ...shuffled, index: 2, track: 'b', repeat: 'all' }).next).toBe('c');
  expect(queueBounds({ list: [], order: [], index: 0, track: '', repeat: 'all' })).toEqual({});
});

test('replacing the queue under a playing track does not skip the first new song', () => {
  expect(queueBounds({ ...shuffled, index: 0, track: 'old', repeat: 'none' }).next).toBe('c');
});
