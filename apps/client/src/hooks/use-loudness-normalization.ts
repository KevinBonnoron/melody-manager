import { useAuth } from 'pocketbase-react-hooks';
import { useCallback, useEffect, useState } from 'react';
import { playbackGain } from '@/lib/loudness';
import { LoudnessLevel } from '@/lib/loudness-level';
import type { Track, User } from '@/shared';

interface Graph {
  context: AudioContext;
  gain: GainNode;
}

// An element can only ever be given one source node.
const graphs = new WeakMap<HTMLAudioElement, Graph>();

function graphFor(audio: HTMLAudioElement): Graph {
  const held = graphs.get(audio);
  if (held) {
    return held;
  }

  const context = new AudioContext();
  const gain = context.createGain();
  context.createMediaElementSource(audio).connect(gain).connect(context.destination);
  const graph = { context, gain };
  graphs.set(audio, graph);

  // A context made before the page was interacted with starts suspended, and
  // everything the element plays then goes nowhere.
  const resume = () => {
    if (context.state !== 'running') {
      void context.resume().catch(() => undefined);
    }
  };
  resume();
  audio.addEventListener('play', resume);
  document.addEventListener('pointerdown', resume);
  document.addEventListener('keydown', resume);
  return graph;
}

/**
 * Evens out how loud tracks sound by passing the element through a gain set
 * from the loudness the server measured. The element is only routed through
 * Web Audio once an account asks for it, since it cannot be routed back.
 *
 * It returns what to call as the element is given a track, so that the level
 * changes with the sound and not with the record, which moves on before it.
 */
export function useLoudnessNormalization(audio: HTMLAudioElement | null, tracksById: ReadonlyMap<string, Track>): (trackId: string) => void {
  const { user } = useAuth<User>();
  const enabled = user?.normalizeLoudness === true;
  const target = user?.loudnessTarget;
  const gainOf = useCallback((trackId: string) => playbackGain(tracksById.get(trackId) ?? null, { normalizeLoudness: enabled, loudnessTarget: target }), [tracksById, enabled, target]);
  const [level] = useState(() => new LoudnessLevel(gainOf));

  useEffect(() => {
    level.follow(gainOf);
  }, [level, gainOf]);

  useEffect(() => {
    if (!audio || !enabled) {
      return;
    }
    try {
      const { gain, context } = graphFor(audio);
      level.route(gain.gain, () => context.currentTime);
    } catch (error) {
      console.error('loudness normalization is unavailable', error);
    }
  }, [level, audio, enabled]);

  return useCallback((trackId: string) => level.hold(trackId), [level]);
}
