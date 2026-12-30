import { Link } from '@tanstack/react-router';
import { useLayoutEffect, useRef, useState } from 'react';
import MarqueeExport from 'react-fast-marquee';
import { resolveAll, useArtistsById } from '@/hooks/use-library-index';
import type { Track } from '@/shared';
import { TrackLike } from './playback-controlts';
import { PlayerArtwork } from './player-artwork';

const Marquee = (MarqueeExport as unknown as { default?: typeof MarqueeExport }).default ?? MarqueeExport;

interface Props {
  track: Track | null;
  coverUrl?: string;
  fallbackTitle?: string;
}

export function TrackInfo({ track, coverUrl, fallbackTitle }: Props) {
  const artists = resolveAll(track?.artists, useArtistsById());
  const title = track?.title ?? fallbackTitle ?? '';
  const trackRef = useRef<HTMLDivElement>(null);
  const probeRef = useRef<HTMLSpanElement>(null);
  const [overflows, setOverflows] = useState(false);

  // biome-ignore lint/correctness/useExhaustiveDependencies: the title is read through the DOM, and it is the signal that a new one has to be measured
  useLayoutEffect(() => {
    const container = trackRef.current;
    if (!container) {
      return;
    }

    const measure = () => setOverflows((probeRef.current?.scrollWidth ?? 0) > container.clientWidth);
    measure();

    const observer = new ResizeObserver(measure);
    observer.observe(container);
    return () => observer.disconnect();
  }, [title]);

  return (
    <div className="player-track flex min-w-0 items-center gap-3">
      {track && coverUrl ? (
        <Link className="shrink-0" to="/albums/$albumId" params={{ albumId: track.album }}>
          <PlayerArtwork coverUrl={coverUrl} title={title} />
        </Link>
      ) : (
        <PlayerArtwork title={title} />
      )}
      <div className="min-w-0 flex-1">
        <div ref={trackRef} className="player-title relative min-w-0 overflow-hidden" title={title}>
          <span ref={probeRef} aria-hidden className="pointer-events-none invisible absolute whitespace-nowrap text-sm font-semibold">
            {title}
          </span>
          {overflows ? (
            <Marquee gradient={false} speed={30} pauseOnHover className="font-semibold text-sm">
              <span className="mr-8">{title}</span>
            </Marquee>
          ) : (
            <p className="font-semibold text-sm truncate">{title}</p>
          )}
        </div>
        <div className="text-xs text-muted-foreground line-clamp-1">
          {artists.map((artist, index) => (
            <span key={artist.id}>
              {index > 0 && ', '}
              <Link to="/artists/$artistId" params={{ artistId: artist.id }} className="hover:underline hover:text-foreground transition-colors">
                {artist.name}
              </Link>
            </span>
          ))}
        </div>
      </div>
      {track && <TrackLike id={track.id} />}
    </div>
  );
}
