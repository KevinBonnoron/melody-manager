import { UpNextDeck, type UpNextSettings } from './up-next-deck';
import { describe, expect, it } from 'bun:test';

class FakeAudio extends EventTarget {
  public src = '';
  public preload = '';
  public currentTime = 0;
  public duration = Number.NaN;
  public paused = true;
  public ended = false;
  public volume = 1;
  public readyState = 0;
  public error: MediaError | null = null;
  public plays = 0;
  public start: () => Promise<void> = () => Promise.resolve();

  public play(): Promise<void> {
    this.paused = false;
    this.plays++;
    return this.start().catch((error) => {
      this.paused = true;
      throw error;
    });
  }

  public pause(): void {
    if (!this.paused) {
      this.paused = true;
      this.dispatchEvent(new Event('pause'));
    }
  }

  public load(): void {}

  public removeAttribute(name: string): void {
    if (name === 'src') {
      this.src = '';
    }
  }

  public reach(time: number): void {
    this.currentTime = time;
    this.dispatchEvent(new Event('timeupdate'));
  }

  public end(): void {
    this.currentTime = this.duration;
    this.ended = true;
    this.paused = true;
    this.dispatchEvent(new Event('pause'));
    this.dispatchEvent(new Event('ended'));
  }
}

const element = (audio: FakeAudio) => audio as unknown as HTMLAudioElement;
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

function setup(over: Partial<UpNextSettings> = {}) {
  const created: FakeAudio[] = [];
  const cues: number[] = [];
  const loads: [HTMLAudioElement, string][] = [];
  let time = 0;
  const steps = new Set<() => void>();
  let refusals = 0;
  let asked = 0;
  const deck = new UpNextDeck({
    create: () => {
      const audio = new FakeAudio();
      created.push(audio);
      return element(audio);
    },
    source: async (trackId, format) => {
      asked++;
      if (refusals > 0) {
        refusals--;
        throw new Error('refused');
      }
      return `/tracks/${trackId}/stream?format=${format}`;
    },
    onLoad: (audio, trackId) => loads.push([audio, trackId]),
    onCue: () => cues.push(time),
    now: () => time,
    every: (run) => {
      steps.add(run);
      return () => steps.delete(run);
    },
  });

  const main = new FakeAudio();
  main.src = '/tracks/a/stream';
  main.duration = 200;
  main.volume = 0.8;
  void main.play();

  let settings: UpNextSettings = { upcoming: 'b', current: 'a', format: 'source', alone: true, volume: 0.8, crossfade: 0, trackDuration: 200, upcomingDuration: 200, ...over };
  deck.update(settings);
  deck.watch(element(main));

  return {
    deck,
    main,
    created,
    cues,
    loads,
    change: (next: Partial<UpNextSettings>) => {
      settings = { ...settings, ...next };
      deck.update(settings);
    },
    advance: (ms: number) => {
      time += ms;
      for (const step of [...steps]) {
        step();
      }
    },
    timers: () => steps.size,
    refuse: (times: number) => {
      refusals = times;
    },
    asked: () => asked,
    preload: async () => {
      main.reach(180);
      await settle();
      return created[0];
    },
  };
}

describe('preloading', () => {
  it('loads nothing while the end is still far off', async () => {
    const { main, created } = setup();
    main.reach(100);
    await settle();

    expect(created).toHaveLength(0);
  });

  it('loads the next track beside the playing one without playing it', async () => {
    const { preload } = setup();
    const next = await preload();

    expect(next.src).toBe('/tracks/b/stream?format=source');
    expect(next.preload).toBe('auto');
    expect(next.plays).toBe(0);
  });

  it('says which element holds the next track before it plays', async () => {
    const { loads, preload } = setup();
    const next = await preload();

    expect(loads).toEqual([[element(next), 'b']]);
    expect(next.plays).toBe(0);
  });

  it('loads it once however often the time moves', async () => {
    const { main, created, preload } = setup();
    await preload();
    main.reach(181);
    main.reach(182);
    await settle();

    expect(created).toHaveLength(1);
  });

  it('starts earlier when the tracks are faded into each other', async () => {
    const { main, created } = setup({ crossfade: 10 });
    main.reach(161);
    await settle();

    expect(created).toHaveLength(1);
  });

  it('falls back on the length the library gives while the element knows none', async () => {
    const { main, created } = setup({ trackDuration: 200 });
    main.duration = Number.POSITIVE_INFINITY;
    main.reach(180);
    await settle();

    expect(created).toHaveLength(1);
  });

  it('drops what it loaded when the queue puts another track next', async () => {
    const { main, created, change, preload } = setup();
    const next = await preload();
    change({ upcoming: 'c' });

    expect(next.src).toBe('');

    main.reach(181);
    await settle();
    expect(created).toHaveLength(1);
    expect(next.src).toBe('/tracks/c/stream?format=source');
  });

  it('drops what it loaded when the format changes', async () => {
    const { change, preload } = setup();
    const next = await preload();
    change({ format: 'mp3' });

    expect(next.src).toBe('');
  });

  it('keeps what it loaded once the record has moved onto it', async () => {
    const { deck, change, preload } = setup();
    const next = await preload();
    change({ upcoming: 'c', current: 'b' });

    expect(deck.take('b')).toBe(element(next));
  });

  it('forgets a load overtaken while its address was being asked for', async () => {
    const { main, created, change } = setup();
    main.reach(180);
    change({ upcoming: 'c' });
    await settle();

    expect(created).toHaveLength(0);
  });
});

describe('when the address is refused', () => {
  it('asks again after a while rather than every time the time moves', async () => {
    const { main, created, advance, refuse, asked } = setup();
    refuse(1);
    main.reach(171);
    await settle();
    main.reach(171.25);
    main.reach(171.5);
    await settle();
    expect(asked()).toBe(1);

    advance(3_000);
    main.reach(174);
    await settle();
    expect(asked()).toBe(2);
    expect(created).toHaveLength(1);
  });

  it('leaves a newer request alone when an older one is refused', async () => {
    const { main, created, change, refuse, asked } = setup();
    refuse(1);
    main.reach(180);
    change({ upcoming: 'c' });
    main.reach(180.25);
    await settle();
    main.reach(180.5);
    await settle();

    expect(asked()).toBe(2);
    expect(created).toHaveLength(1);
  });
});

describe('handing over', () => {
  it('hands over the track it loaded, at the level the player is at', async () => {
    const { deck, preload } = setup();
    const next = await preload();
    next.volume = 0.1;

    expect(deck.take('b')).toBe(element(next));
    expect(next.volume).toBe(0.8);
  });

  it('hands over nothing for a track it did not load, and keeps what it did', async () => {
    const { deck, preload } = setup();
    const next = await preload();

    expect(deck.take('c')).toBeNull();
    expect(deck.take('b')).toBe(element(next));
  });

  it('hands over nothing asked to start further in than its beginning', async () => {
    const { deck, preload } = setup();
    await preload();

    expect(deck.take('b', 30)).toBeNull();
  });

  it('hands over nothing that failed to load', async () => {
    const { deck, preload } = setup();
    const next = await preload();
    next.error = { code: 4 } as MediaError;

    expect(deck.take('b')).toBeNull();
  });

  it('stops the element it took back and loads the next track into it', async () => {
    const { deck, main, created, change, preload } = setup();
    const next = await preload();
    deck.take('b');
    deck.release(element(main));

    expect(main.paused).toBe(true);
    expect(main.src).toBe('');

    change({ upcoming: 'c', current: 'b' });
    next.duration = 200;
    void next.play();
    deck.watch(element(next));
    next.reach(180);
    await settle();

    expect(created).toHaveLength(1);
    expect(main.src).toBe('/tracks/c/stream?format=source');
  });
});

describe('without a crossfade', () => {
  it('starts the next track the moment the playing one ends', async () => {
    const { main, cues, preload } = setup();
    const next = await preload();
    main.end();

    expect(next.paused).toBe(false);
    expect(next.volume).toBe(0.8);
    expect(cues).toHaveLength(0);
  });

  it('waits to be told when other devices are playing too', async () => {
    const { deck, main, preload } = setup({ alone: false });
    const next = await preload();
    main.end();

    expect(next.plays).toBe(0);
    expect(deck.take('b')).toBe(element(next));
  });

  it('stops what it started when the server plays something else', async () => {
    const { deck, main, preload } = setup();
    const next = await preload();
    main.end();

    expect(deck.take('c')).toBeNull();
    expect(next.paused).toBe(true);
    expect(next.src).toBe('');
  });
});

describe('with a crossfade', () => {
  const ready = async (context: ReturnType<typeof setup>) => {
    const next = await context.preload();
    next.readyState = 4;
    return next;
  };

  it('starts the next track silently and reports the end once the fade begins', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();

    expect(next.plays).toBe(1);
    expect(next.volume).toBe(0);
    expect(context.cues).toHaveLength(1);

    context.main.reach(196);
    expect(context.cues).toHaveLength(1);
    expect(next.plays).toBe(1);
  });

  it('fades over what is left of the track', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();
    context.advance(2500);

    expect(context.main.volume).toBeCloseTo(0.8 * Math.SQRT1_2);
    expect(next.volume).toBeCloseTo(0.8 * Math.SQRT1_2);
  });

  it('keeps fading the old track out after handing the new one over', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();
    expect(context.deck.take('b')).toBe(element(next));
    context.deck.release(element(context.main));

    expect(context.main.paused).toBe(false);

    context.advance(5000);
    expect(context.main.paused).toBe(true);
    expect(context.main.src).toBe('');
    expect(next.volume).toBe(0.8);
  });

  it('follows the volume while fading', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();
    context.change({ volume: 0.4 });
    context.advance(5000);

    expect(next.volume).toBe(0.4);
  });

  it('waits for the next track to be able to play, and then starts it at the end', async () => {
    const context = setup({ crossfade: 6 });
    const next = await context.preload();
    context.main.reach(195);
    await settle();

    expect(next.plays).toBe(0);
    expect(context.cues).toHaveLength(0);

    context.main.end();
    expect(next.plays).toBe(1);
    expect(next.volume).toBe(0.8);
  });

  it('stops the fade and the next track when the player is paused', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();
    context.advance(2500);
    context.main.pause();

    expect(next.paused).toBe(true);
    expect(next.src).toBe('');
    expect(context.main.volume).toBe(0.8);
  });

  it('stops the old track when the new one is paused mid-fade', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();
    context.deck.take('b');
    context.deck.release(element(context.main));
    context.deck.watch(element(next));
    next.pause();

    expect(context.main.paused).toBe(true);
    expect(next.volume).toBe(0.8);
  });

  it('stops the fade when another track is played instead', async () => {
    const context = setup({ crossfade: 6 });
    const next = await ready(context);
    context.main.reach(195);
    await settle();

    expect(context.deck.take('c')).toBeNull();
    expect(next.paused).toBe(true);
    expect(context.main.volume).toBe(0.8);
  });

  it('does not fade when other devices are playing too', async () => {
    const context = setup({ crossfade: 6, alone: false });
    const next = await ready(context);
    context.main.reach(195);
    await settle();

    expect(next.plays).toBe(0);
    expect(context.cues).toHaveLength(0);
  });

  it('keeps the fade to half of a short track that follows', async () => {
    const context = setup({ crossfade: 12, upcomingDuration: 10 });
    const next = await ready(context);
    context.main.reach(190);
    expect(next.plays).toBe(0);

    context.main.reach(195);
    await settle();
    expect(next.plays).toBe(1);
  });

  it('finishes the running fade before starting another', async () => {
    const context = setup({ crossfade: 12 });
    const second = await ready(context);
    context.main.reach(190);
    await settle();
    context.deck.take('b');
    context.deck.release(element(context.main));
    context.change({ upcoming: 'c', current: 'b' });
    context.deck.watch(element(second));

    second.duration = 10;
    second.reach(1);
    await settle();
    const third = context.created[1];
    third.readyState = 4;
    context.advance(5_000);
    expect(context.main.paused).toBe(false);
    second.reach(5);
    await settle();

    expect(third.plays).toBe(1);
    expect(context.main.paused).toBe(true);
    expect(context.main.src).toBe('');
    expect(context.timers()).toBe(1);

    second.pause();
    expect(third.paused).toBe(true);
    expect(context.timers()).toBe(0);
  });
});

describe('when the next track cannot start', () => {
  const refused = () => Promise.reject(new DOMException('no user gesture', 'NotAllowedError'));

  it('keeps the playing one at its level and leaves its end to be reported as usual', async () => {
    const { deck, main, created, cues, advance, timers, preload } = setup({ crossfade: 6 });
    const next = await preload();
    next.readyState = 4;
    next.start = refused;
    main.reach(195);
    await settle();
    advance(2_500);

    expect(main.paused).toBe(false);
    expect(main.volume).toBe(0.8);
    expect(cues).toHaveLength(0);
    expect(timers()).toBe(0);
    expect(next.src).toBe('');

    main.reach(198);
    await settle();
    expect(next.plays).toBe(1);
    expect(next.src).toBe('');
    expect(created).toHaveLength(1);

    main.end();
    expect(deck.take('b')).toBeNull();
  });

  it('hands over nothing when it was refused at the very end', async () => {
    const { deck, main, preload } = setup();
    const next = await preload();
    next.start = refused;
    main.end();
    await settle();

    expect(deck.take('b')).toBeNull();
    expect(next.src).toBe('');
  });

  it('tries again for the track after', async () => {
    const { deck, main, change, preload } = setup();
    const next = await preload();
    next.start = refused;
    main.end();
    await settle();
    deck.take('b');

    change({ upcoming: 'b', current: 'b' });
    main.ended = false;
    main.paused = false;
    main.reach(180);
    await settle();
    expect(next.src).toBe('/tracks/b/stream?format=source');
  });
});

describe('while the next track is still starting', () => {
  const slow = async () => {
    const context = setup({ crossfade: 6 });
    const next = await context.preload();
    next.readyState = 4;
    let started: () => void = () => undefined;
    next.start = () => new Promise((resolve) => (started = resolve));
    context.main.reach(195);
    await settle();
    return { ...context, next, started: () => started() };
  };

  it('fades only once it is heard, over what is left by then', async () => {
    const { main, next, cues, advance, started } = await slow();
    advance(1_000);
    expect(main.volume).toBe(0.8);
    expect(cues).toHaveLength(0);

    main.currentTime = 196;
    started();
    await settle();
    expect(cues).toHaveLength(1);
    advance(2_000);
    expect(main.volume).toBeCloseTo(0.8 * Math.SQRT1_2);
    expect(next.volume).toBeCloseTo(0.8 * Math.SQRT1_2);
  });

  it('is at its level when the playing one ends first', async () => {
    const { deck, main, next, cues, timers, started } = await slow();
    main.end();
    started();
    await settle();

    expect(next.volume).toBe(0.8);
    expect(cues).toHaveLength(0);
    expect(timers()).toBe(0);
    expect(deck.take('b')).toBe(element(next));
  });

  it('is dropped when the player is paused or something else comes next', async () => {
    const paused = await slow();
    paused.main.pause();
    paused.started();
    await settle();
    expect(paused.next.paused).toBe(true);
    expect(paused.cues).toHaveLength(0);

    const requeued = await slow();
    requeued.change({ upcoming: 'c' });
    requeued.started();
    await settle();
    expect(requeued.next.paused).toBe(true);
    expect(requeued.main.volume).toBe(0.8);
    expect(requeued.cues).toHaveLength(0);
  });
});

describe('halt', () => {
  it('stops the next track started after the playing one ended', async () => {
    const { deck, main, preload } = setup();
    const next = await preload();
    main.end();
    deck.watch(null);
    main.pause();
    expect(next.paused).toBe(false);

    deck.halt();
    expect(next.paused).toBe(true);
    expect(next.src).toBe('');
  });

  it('keeps what is loaded but not started', async () => {
    const { deck, preload } = setup();
    const next = await preload();
    deck.halt();

    expect(deck.take('b')).toBe(element(next));
  });
});
