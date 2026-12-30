import { Loader2, Pause, Play, Volume2 } from 'lucide-react';
import type { ReactNode } from 'react';
import { Card } from '@/components/ui/card';
import { cn } from '@/lib/utils';
import type { Skin } from '@/providers/ThemeProvider';
import './media-card.css';

interface Playback {
  available: boolean;
  current: boolean;
  playing: boolean;
  loading: boolean;
  label: string;
  onToggle: () => void;
}

interface Props {
  skin: Skin;
  kind: 'album' | 'artist' | 'playlist' | 'track' | 'create';
  artwork: ReactNode;
  coverLink?: (content: ReactNode) => ReactNode;
  title: ReactNode;
  subtitle?: ReactNode;
  details?: ReactNode;
  badge?: ReactNode;
  playback?: Playback;
  unavailable?: string;
}

export function MediaCard({ skin, kind, artwork, coverLink, title, subtitle, details, badge, playback, unavailable }: Props) {
  const control = playback?.available ? (
    <PlaybackControl playback={playback} />
  ) : !playback && kind === 'album' ? (
    <span className="media-play" aria-hidden="true">
      <Play fill="currentColor" />
    </span>
  ) : null;
  const mark = badge && <div className="media-badge">{badge}</div>;
  const face = (
    <>
      <div className="media-artwork">{artwork}</div>
      {skin !== 'studio' && mark}
      {playback?.current && (kind !== 'track' || !playback.loading) && (
        <span className="media-current" aria-hidden="true">
          <Volume2 className="size-3.5" />
        </span>
      )}
      {control}
    </>
  );
  return (
    <Card data-design={skin} data-kind={kind} title={unavailable} onClick={kind === 'track' && playback?.available && !playback.loading ? playback.onToggle : undefined} className={cn('media-card relative min-w-0 overflow-hidden p-0 gap-0', unavailable && 'opacity-45 saturate-0', playback?.current && 'playing-ring')}>
      <div className="media-face">{coverLink ? coverLink(face) : face}</div>
      <div className={cn('media-caption', control && 'media-caption-action')}>
        <h3 className="media-title truncate">{title}</h3>
        {subtitle && <div className="media-subtitle truncate">{subtitle}</div>}
        {(details || (skin === 'studio' && mark)) && (
          <div className="media-details">
            {skin === 'studio' && mark}
            {details}
          </div>
        )}
      </div>
    </Card>
  );
}

function PlaybackControl({ playback }: { playback: Playback }) {
  const { playing, loading, label, onToggle } = playback;
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={playing}
      aria-busy={loading || undefined}
      disabled={loading}
      className="media-play"
      onClick={(event) => {
        event.preventDefault();
        event.stopPropagation();
        onToggle();
      }}
    >
      {loading ? <Loader2 className="motion-safe:animate-spin" /> : playing ? <Pause fill="currentColor" /> : <Play fill="currentColor" />}
    </button>
  );
}
