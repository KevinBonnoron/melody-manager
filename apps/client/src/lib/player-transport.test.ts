import { playerTransport } from './player-transport';
import { describe, expect, it } from 'bun:test';

function playback() {
  const device = Promise.withResolvers<void>();
  const state = { track: 'a' };
  const resumed: string[] = [];
  const failures: { error: unknown; whenLost: string }[] = [];
  const send = playerTransport({
    snapshot: () => state,
    ensurePlayingHere: () => device.promise,
    give: async (order) => {
      await order();
    },
    refused(error, whenLost) {
      failures.push({ error, whenLost });
    },
  });
  const resume = async () => {
    resumed.push(state.track);
    return state;
  };
  return { device, state, failures, resumed, resume: () => send(resume, 'MusicPlayer.deviceError', true), send };
}

describe('playerTransport', () => {
  it('declines a stale order without reporting a device fault when the track changes while waiting', async () => {
    const { device, state, failures, resumed, resume } = playback();
    const result = resume();
    state.track = 'b';
    device.resolve();

    expect(await result).toBe(false);
    expect(resumed).toEqual([]);
    expect(failures).toEqual([]);
  });

  it('applies the order once the device is ready and the track is still current', async () => {
    const { device, failures, resumed, resume } = playback();
    const result = resume();
    expect(resumed).toEqual([]);
    device.resolve();

    expect(await result).toBe(true);
    expect(resumed).toEqual(['a']);
    expect(failures).toEqual([]);
  });

  it('reports a device failure and leaves playback paused', async () => {
    const { device, failures, resumed, resume } = playback();
    const result = resume();
    const error = new Error('device unavailable');
    device.reject(error);

    expect(await result).toBe(false);
    expect(resumed).toEqual([]);
    expect(failures).toEqual([{ error, whenLost: 'MusicPlayer.deviceError' }]);
  });

  it('reports a rejected order even when no device is needed', async () => {
    const { failures, send } = playback();
    const error = new Error('offline');
    expect(await send(() => Promise.reject(error), 'MusicPlayer.playbackErrorGeneric')).toBe(false);
    expect(failures).toEqual([{ error, whenLost: 'MusicPlayer.playbackErrorGeneric' }]);
  });
});
