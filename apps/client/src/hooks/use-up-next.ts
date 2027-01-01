import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { createAudio } from '@/lib/audio-element';
import { config } from '@/lib/config';
import { rememberCrossfade, storedCrossfade, subscribeCrossfade } from '@/lib/crossfade';
import { getStreamToken } from '@/lib/stream-token';
import { UpNextDeck, type UpNextSettings } from '@/lib/up-next-deck';
import { subscribeVolumeSettable, volumeSettable } from '@/lib/volume-control';

async function streamSource(trackId: string, format: string): Promise<string> {
  const params = new URLSearchParams();
  if (format !== 'source') {
    params.set('transcode', format);
  }
  params.set('token', await getStreamToken(trackId));
  return `${config.server.url}/tracks/${trackId}/stream?${params.toString()}`;
}

/** useCrossfade is the crossfade length set on this device, in seconds, and the way to change it. */
export function useCrossfade(): [number, (seconds: number) => void] {
  const seconds = useSyncExternalStore(subscribeCrossfade, storedCrossfade, () => 0);
  return [seconds, rememberCrossfade];
}

/** useCanCrossfade is whether this device lets the page set how loud each track is, which a fade needs. */
export function useCanCrossfade(): boolean {
  return useSyncExternalStore(subscribeVolumeSettable, volumeSettable, () => false);
}

interface UpNextOptions extends Omit<UpNextSettings, 'crossfade'> {
  media: HTMLAudioElement | null;
  onCue: () => void;
  onLoad: (element: HTMLAudioElement, trackId: string) => void;
}

/** useUpNext keeps the next track loaded beside the playing one and blends into it. */
export function useUpNext({ media, onCue, onLoad, upcoming, current, format, alone, volume, trackDuration, upcomingDuration }: UpNextOptions): UpNextDeck {
  const [chosen] = useCrossfade();
  const crossfade = useCanCrossfade() ? chosen : 0;
  const cueRef = useRef(onCue);
  const [deck] = useState(() => new UpNextDeck({ create: createAudio, source: streamSource, onLoad, onCue: () => cueRef.current() }));

  useEffect(() => {
    cueRef.current = onCue;
  }, [onCue]);

  useEffect(() => {
    deck.update({ upcoming, current, format, alone, volume, crossfade, trackDuration, upcomingDuration });
  }, [deck, upcoming, current, format, alone, volume, crossfade, trackDuration, upcomingDuration]);

  useEffect(() => {
    deck.watch(media);
  }, [deck, media]);

  useEffect(() => () => deck.dispose(), [deck]);

  return deck;
}
