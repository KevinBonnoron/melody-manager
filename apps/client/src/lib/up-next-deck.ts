import { cueDue, durationOf, fadeGains, fadeLength, preloadDue } from './up-next';

const HAVE_FUTURE_DATA = 3;

const FADE_STEP_MS = 50;

// A preloaded track holds its beginning, so an order to start it further in
// than this is loaded the usual way.
const FROM_THE_TOP = 1;

// How long a track whose address was refused is left before it is asked for
// again: the time moves several times a second.
const RETRY_MS = 3_000;

export interface UpNextSettings {
  /** The track that follows the one playing here, null when nothing does or this device is not playing. */
  upcoming: string | null;
  /** The track the record names, which a prepared track may have just become. */
  current: string;
  format: string;
  /** Only this device is playing, so it may move on to the next track without waiting to be told. */
  alone: boolean;
  volume: number;
  crossfade: number;
  trackDuration: number;
  upcomingDuration: number;
}

export interface UpNextDeckOptions {
  create: () => HTMLAudioElement;
  source: (trackId: string, format: string) => Promise<string>;
  /** An element has just been given a track, and is not playing it yet. */
  onLoad?: (element: HTMLAudioElement, trackId: string) => void;
  /** The playing track is fading out: its end is reported now rather than when it falls silent. */
  onCue: () => void;
  now?: () => number;
  every?: (run: () => void, ms: number) => () => void;
}

interface Prepared {
  trackId: string;
  format: string;
  element: HTMLAudioElement;
  started: boolean;
}

interface Fade {
  from: HTMLAudioElement;
  to: HTMLAudioElement;
  begun: number;
  length: number;
  stop: () => void;
}

/**
 * UpNextDeck loads the next track into a second element while the current one
 * plays, and hands it over when the server says to play it. Playing alone, it
 * starts that element itself as the current track ends, or fades the two into
 * each other, so the order that follows finds the sound already there.
 */
export class UpNextDeck {
  private readonly options: UpNextDeckOptions;
  private readonly now: () => number;
  private readonly every: (run: () => void, ms: number) => () => void;
  private settings: UpNextSettings = { upcoming: null, current: '', format: 'source', alone: false, volume: 1, crossfade: 0, trackDuration: 0, upcomingDuration: 0 };
  private prepared: Prepared | null = null;
  private preparing: { trackId: string; format: string } | null = null;
  private refused: { trackId: string; format: string; until: number } | null = null;
  private request = 0;
  private readonly spares: HTMLAudioElement[] = [];
  private fade: Fade | null = null;
  private main: HTMLAudioElement | null = null;
  private watched: HTMLAudioElement | null = null;

  public constructor(options: UpNextDeckOptions) {
    this.options = options;
    this.now = options.now ?? (() => performance.now());
    this.every =
      options.every ??
      ((run, ms) => {
        const timer = setInterval(run, ms);
        return () => clearInterval(timer);
      });
  }

  public update(settings: UpNextSettings): void {
    this.settings = settings;
    const prepared = this.prepared;
    if (prepared && !prepared.started && !this.wanted(prepared.trackId, prepared.format)) {
      this.discard();
    }
    if (this.preparing && !this.wanted(this.preparing.trackId, this.preparing.format)) {
      this.preparing = null;
      this.request++;
    }
  }

  /** watch follows the element playing the record's track here, or nothing when none is. */
  public watch(media: HTMLAudioElement | null): void {
    if (media === this.watched) {
      return;
    }
    if (this.watched) {
      this.watched.removeEventListener('timeupdate', this.onTime);
      this.watched.removeEventListener('ended', this.onEnded);
      this.watched.removeEventListener('pause', this.onPause);
    }
    this.watched = media;
    if (media) {
      this.main = media;
      media.addEventListener('timeupdate', this.onTime);
      media.addEventListener('ended', this.onEnded);
      media.addEventListener('pause', this.onPause);
    }
  }

  /**
   * take hands over the element holding a track the server has just said to
   * play, or null when it is not the one prepared. Anything started for a
   * track that is not to be played is stopped.
   */
  public take(trackId: string, from = 0): HTMLAudioElement | null {
    const prepared = this.prepared;
    this.refused = null;
    if (!prepared || prepared.trackId !== trackId || prepared.format !== this.settings.format || from > FROM_THE_TOP || prepared.element.error) {
      this.cut();
      return null;
    }

    this.prepared = null;
    if (this.fade && this.fade.to !== prepared.element) {
      this.cut();
    }
    if (!this.fade) {
      prepared.element.volume = this.settings.volume;
    }
    this.main = prepared.element;
    return prepared.element;
  }

  /** release takes back the element that was playing before the one handed over. */
  public release(element: HTMLAudioElement): void {
    if (this.fade?.from === element) {
      return;
    }
    element.pause();
    this.recycle(element);
  }

  /**
   * halt stops everything started here. The element the player knows about may
   * have ended already, and pausing it then says nothing about the next one.
   */
  public halt(): void {
    this.cut();
  }

  public dispose(): void {
    this.watch(null);
    this.cut();
    this.discard();
    this.preparing = null;
    this.request++;
  }

  private readonly onTime = (event: Event) => {
    if (this.fade) {
      this.step(this.fade);
    }
    if (event.target === this.main) {
      this.tick();
    }
  };

  private readonly onEnded = (event: Event) => {
    if (event.target === this.main) {
      this.carryOn();
    }
  };

  private readonly onPause = (event: Event) => {
    const media = event.target as HTMLAudioElement;
    if (media === this.main && !media.ended) {
      this.cut();
    }
  };

  private wanted(trackId: string, format: string): boolean {
    return format === this.settings.format && (trackId === this.settings.upcoming || trackId === this.settings.current);
  }

  private holds(trackId: string): boolean {
    const format = this.settings.format;
    const prepared = this.prepared;
    const preparing = this.preparing;
    return (prepared !== null && prepared.trackId === trackId && prepared.format === format) || (preparing !== null && preparing.trackId === trackId && preparing.format === format);
  }

  private refusedLately(trackId: string): boolean {
    const refused = this.refused;
    return refused !== null && refused.trackId === trackId && refused.format === this.settings.format && this.now() < refused.until;
  }

  private tick(): void {
    const media = this.main;
    const { upcoming, crossfade, trackDuration, upcomingDuration, alone } = this.settings;
    if (!media || media.paused || !upcoming) {
      return;
    }
    const duration = durationOf(media.duration, trackDuration);
    if (duration === 0) {
      return;
    }

    const remaining = duration - media.currentTime;
    if (preloadDue(remaining, crossfade) && !this.holds(upcoming) && !this.refusedLately(upcoming)) {
      void this.prepare(upcoming, this.settings.format);
    }

    const prepared = this.prepared;
    if (!alone || !prepared || prepared.started || prepared.trackId !== upcoming || prepared.element.error || prepared.element.readyState < HAVE_FUTURE_DATA) {
      return;
    }
    if (cueDue(remaining, fadeLength(crossfade, duration, durationOf(prepared.element.duration, upcomingDuration)))) {
      void this.cue(media, prepared);
    }
  }

  private async prepare(trackId: string, format: string): Promise<void> {
    if (this.prepared?.started) {
      return;
    }
    this.discard();
    const request = ++this.request;
    this.preparing = { trackId, format };

    let url: string;
    try {
      url = await this.options.source(trackId, format);
    } catch {
      if (request === this.request) {
        this.preparing = null;
        this.refused = { trackId, format, until: this.now() + RETRY_MS };
      }
      return;
    }
    if (request !== this.request || this.prepared?.started) {
      return;
    }

    this.preparing = null;
    const element = this.spares.pop() ?? this.options.create();
    element.preload = 'auto';
    element.src = url;
    this.options.onLoad?.(element, trackId);
    this.prepared = { trackId, format, element, started: false };
  }

  /**
   * cue starts the next track silently and fades into it once it is really
   * playing. A browser can refuse to start it, and the playing track then goes
   * on to its end as if nothing had been prepared.
   */
  private async cue(from: HTMLAudioElement, prepared: Prepared): Promise<void> {
    if (this.fade) {
      this.finish(this.fade);
    }
    const to = prepared.element;
    to.volume = 0;
    if (!(await this.begin(prepared)) || this.main !== from || from.ended) {
      return;
    }
    if (prepared.trackId !== this.settings.upcoming) {
      this.discard();
      return;
    }

    const left = durationOf(from.duration, this.settings.trackDuration) - from.currentTime;
    const fade: Fade = { from, to, begun: this.now(), length: left * 1000, stop: () => undefined };
    fade.stop = this.every(() => this.step(fade), FADE_STEP_MS);
    this.fade = fade;
    this.options.onCue();
  }

  private step(fade: Fade): void {
    if (this.fade !== fade) {
      return;
    }
    const progress = fade.length > 0 ? (this.now() - fade.begun) / fade.length : 1;
    const { outgoing, incoming } = fadeGains(progress);
    fade.from.volume = this.settings.volume * outgoing;
    fade.to.volume = this.settings.volume * incoming;
    if (progress >= 1) {
      this.finish(fade);
    }
  }

  private finish(fade: Fade): void {
    fade.stop();
    this.fade = null;
    fade.to.volume = this.settings.volume;
    if (fade.from !== this.main) {
      fade.from.pause();
      this.recycle(fade.from);
    }
  }

  /** carryOn starts the next track the moment the current one ends, when no fade did already. */
  private carryOn(): void {
    const { alone, upcoming, volume } = this.settings;
    const prepared = this.prepared;
    if (!alone || !prepared || prepared.trackId !== upcoming || prepared.element.error) {
      return;
    }
    if (!this.fade) {
      prepared.element.volume = volume;
    }
    if (!prepared.started) {
      void this.begin(prepared);
    }
  }

  /**
   * begin says whether the prepared track is playing and still the one held.
   * A refused one is let go and not prepared again before the next order.
   */
  private async begin(prepared: Prepared): Promise<boolean> {
    prepared.started = true;
    try {
      await prepared.element.play();
    } catch {
      if (this.prepared === prepared) {
        this.refused = { trackId: prepared.trackId, format: prepared.format, until: Number.POSITIVE_INFINITY };
        this.discard();
      }
      return false;
    }
    return this.prepared === prepared;
  }

  /** cut stops whatever is moving from one track to the next and leaves the playing one at its level. */
  private cut(): void {
    const fade = this.fade;
    if (fade) {
      fade.stop();
      this.fade = null;
      if (fade.from !== this.main) {
        fade.from.pause();
        this.recycle(fade.from);
      }
    }
    if (this.prepared?.started) {
      this.discard();
    }
    if (this.main) {
      this.main.volume = this.settings.volume;
    }
  }

  private discard(): void {
    const prepared = this.prepared;
    if (!prepared) {
      return;
    }
    this.prepared = null;
    prepared.element.pause();
    this.recycle(prepared.element);
  }

  private recycle(element: HTMLAudioElement): void {
    element.removeAttribute('src');
    element.load();
    if (element !== this.main && !this.spares.includes(element)) {
      this.spares.push(element);
    }
  }
}
