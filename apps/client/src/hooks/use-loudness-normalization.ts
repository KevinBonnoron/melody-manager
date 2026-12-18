import { useAuth } from 'pocketbase-react-hooks';
import { useEffect, useRef, useState } from 'react';
import { playbackGain } from '@/lib/loudness';
import type { Track, User } from '@/shared';

interface Graph {
  context: AudioContext;
  gain: GainNode;
}

// A new track takes its level at once; a measurement arriving while it plays
// eases in rather than jumping.
const NEW_TRACK_S = 0.02;
const SAME_TRACK_S = 1;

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
 */
export function useLoudnessNormalization(audio: HTMLAudioElement | null, track: Track | null) {
  const { user } = useAuth<User>();
  const enabled = user?.normalizeLoudness === true;
  const [graph, setGraph] = useState<Graph | null>(null);
  const trackRef = useRef<string | null>(null);

  useEffect(() => {
    if (!audio || !enabled) {
      return;
    }
    try {
      setGraph(graphFor(audio));
    } catch (error) {
      console.error('loudness normalization is unavailable', error);
    }
  }, [audio, enabled]);

  const gain = playbackGain(track, user);
  useEffect(() => {
    if (!graph) {
      return;
    }
    const id = track?.id ?? null;
    const settle = trackRef.current === id ? SAME_TRACK_S : NEW_TRACK_S;
    trackRef.current = id;
    graph.gain.gain.setTargetAtTime(gain, graph.context.currentTime, settle);
  }, [graph, gain, track?.id]);
}
