import { useAuth } from 'pocketbase-react-hooks';
import { useCallback, useEffect, useState } from 'react';
import { playbackGain } from '@/lib/loudness';
import { LoudnessLevels, type Routed } from '@/lib/loudness-level';
import type { Track, User } from '@/shared';

// An element can only ever be given one source node.
const gains = new WeakMap<HTMLAudioElement, GainNode>();

let shared: AudioContext | null = null;

/** One context for every element: one made later, with nobody touching the page, could stay suspended. */
function contextFor(): AudioContext {
  if (!shared) {
    shared = new AudioContext();
    document.addEventListener('pointerdown', resume);
    document.addEventListener('keydown', resume);
    resume();
  }
  return shared;
}

// A context made before the page was interacted with starts suspended, and
// everything the elements play then goes nowhere.
function resume(): void {
  if (shared && shared.state !== 'running') {
    void shared.resume().catch(() => undefined);
  }
}

function connect(audio: HTMLAudioElement): Routed | null {
  try {
    const context = contextFor();
    let gain = gains.get(audio);
    if (!gain) {
      gain = context.createGain();
      context.createMediaElementSource(audio).connect(gain).connect(context.destination);
      gains.set(audio, gain);
      audio.addEventListener('play', resume);
    }
    return { param: gain.gain, now: () => context.currentTime };
  } catch (error) {
    console.error('loudness normalization is unavailable', error);
    return null;
  }
}

/**
 * Evens out how loud tracks sound by passing each element through a gain set
 * from the loudness the server measured. Elements are only routed through Web
 * Audio once an account asks for it, since they cannot be routed back.
 *
 * It returns what to call as an element is given a track, so that the level
 * changes with the sound and not with the record, which moves on before it.
 */
export function useLoudnessNormalization(tracksById: ReadonlyMap<string, Track>): (audio: HTMLAudioElement, trackId: string) => void {
  const { user } = useAuth<User>();
  const enabled = user?.normalizeLoudness === true;
  const target = user?.loudnessTarget;
  const gainOf = useCallback((trackId: string) => playbackGain(tracksById.get(trackId) ?? null, { normalizeLoudness: enabled, loudnessTarget: target }), [tracksById, enabled, target]);
  const [levels] = useState(() => new LoudnessLevels(gainOf));

  useEffect(() => {
    levels.follow(gainOf);
  }, [levels, gainOf]);

  useEffect(() => {
    if (enabled) {
      levels.route(connect);
    }
  }, [levels, enabled]);

  return useCallback((audio: HTMLAudioElement, trackId: string) => levels.hold(audio, trackId), [levels]);
}
