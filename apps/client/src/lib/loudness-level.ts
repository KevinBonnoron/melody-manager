const SETTLE_S = 1;

export type Level = Pick<AudioParam, 'setValueAtTime' | 'setTargetAtTime' | 'cancelScheduledValues'>;

/**
 * LoudnessLevel keeps an element's gain on the track it holds, which is not
 * always the one the record names: the record moves on first, and the element
 * goes on playing the old track until the next one is loaded into it.
 */
export class LoudnessLevel {
  private trackId: string | null = null;
  private factor: number | null = null;
  private level: { param: Level; now: () => number } | null = null;

  public constructor(private gainOf: (trackId: string) => number) {}

  /** route gives the gain to act on, once the element passes through one. */
  public route(param: Level, now: () => number): void {
    this.level = { param, now };
    this.factor = null;
    this.jump();
  }

  /** hold is called as the element is given a track: its level applies at once. */
  public hold(trackId: string): void {
    this.trackId = trackId;
    this.jump();
  }

  /** follow eases into a level that changed under the track being played, by a measurement or a setting. */
  public follow(gainOf: (trackId: string) => number): void {
    this.gainOf = gainOf;
    const factor = this.wanted();
    if (!this.level || factor === this.factor) {
      return;
    }
    this.factor = factor;
    this.level.param.setTargetAtTime(factor, this.level.now(), SETTLE_S);
  }

  private jump(): void {
    if (!this.level) {
      return;
    }
    const at = this.level.now();
    this.factor = this.wanted();
    this.level.param.cancelScheduledValues(at);
    this.level.param.setValueAtTime(this.factor, at);
  }

  private wanted(): number {
    return this.trackId === null ? 1 : this.gainOf(this.trackId);
  }
}

export interface Routed {
  param: Level;
  now: () => number;
}

/**
 * LoudnessLevels keeps one level per element: while two tracks overlap, each
 * is heard at its own.
 */
export class LoudnessLevels {
  private readonly levels = new Map<HTMLAudioElement, LoudnessLevel>();
  private connect: ((audio: HTMLAudioElement) => Routed | null) | null = null;

  public constructor(private gainOf: (trackId: string) => number) {}

  /** hold is called as an element is given a track, before it plays. */
  public hold(audio: HTMLAudioElement, trackId: string): void {
    const known = this.levels.get(audio);
    const level = known ?? new LoudnessLevel(this.gainOf);
    level.hold(trackId);
    if (!known) {
      this.levels.set(audio, level);
      this.routeOne(audio, level);
    }
  }

  /** route passes every element through a gain, those still to come included. */
  public route(connect: (audio: HTMLAudioElement) => Routed | null): void {
    this.connect = connect;
    for (const [audio, level] of this.levels) {
      this.routeOne(audio, level);
    }
  }

  public follow(gainOf: (trackId: string) => number): void {
    this.gainOf = gainOf;
    for (const level of this.levels.values()) {
      level.follow(gainOf);
    }
  }

  private routeOne(audio: HTMLAudioElement, level: LoudnessLevel): void {
    const routed = this.connect?.(audio);
    if (routed) {
      level.route(routed.param, routed.now);
    }
  }
}
