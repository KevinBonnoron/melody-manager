import { useNavigate } from '@tanstack/react-router';
import { Pause, Play, Volume2, VolumeX, X } from 'lucide-react';
import { type PointerEvent, type ReactNode, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { encoreClient } from '@/clients/encore.client';
import { uploadPlaylistCover } from '@/clients/playlists.client';
import { useMusicPlayer } from '@/contexts/music-player-context';
import type { Encore, Playlist, Track } from '@/shared';
import { renderEncoreCover, renderEncoreImage, shareEncoreImage } from './encore-image';
import { ClockSlide, DiscoverySlide, FirstPlaySlide, GenresSlide, IntroSlide, MinutesSlide, PersonaSlide, RhythmSlide, SummarySlide, TopAlbumSlide, TopArtistSlide, TopTrackSlide } from './encore-slides';
import type { EncoreLibrary } from './use-encore-library';

interface Slide {
  id: string;
  hue: number | null;
  duration: number | null;
  content: ReactNode;
}

const HOLD_TO_PAUSE_MS = 180;

export function EncoreStage({ hue, children, onClose, label }: { hue: number | null; children: ReactNode; onClose: () => void; label: string }) {
  const { t } = useTranslation();
  const dialog = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const root = document.documentElement;
    const app = document.getElementById('root');
    const previousOverflow = root.style.overflow;
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    root.style.overflow = 'hidden';
    app?.setAttribute('inert', '');
    dialog.current?.focus();
    return () => {
      root.style.overflow = previousOverflow;
      app?.removeAttribute('inert');
      if (previousFocus?.isConnected) {
        previousFocus.focus();
      }
    };
  }, []);

  return createPortal(
    <div ref={dialog} tabIndex={-1} className="fixed inset-0 z-[60] flex items-center justify-center bg-black/85 outline-none backdrop-blur-sm" role="dialog" aria-modal="true" aria-label={label}>
      <div className="relative h-dvh w-full overflow-hidden text-white sm:aspect-[9/16] sm:h-[min(92dvh,860px)] sm:w-auto sm:rounded-3xl sm:shadow-2xl">
        <EncoreBackdrop hue={hue} />
        <button type="button" onClick={onClose} aria-label={t('Encore.close')} className="absolute top-6 right-4 z-30 rounded-full p-2 text-white/80 transition-colors hover:bg-white/15 hover:text-white">
          <X className="h-5 w-5" />
        </button>
        {children}
      </div>
    </div>,
    document.body,
  );
}

function EncoreBackdrop({ hue }: { hue: number | null }) {
  const base = hue ?? 'var(--hue)';
  return (
    <div key={base} className="encore-fade absolute inset-0 overflow-hidden" style={{ background: `linear-gradient(160deg, oklch(0.34 0.15 ${base}), oklch(0.14 0.07 calc(${base} + 40)))` }}>
      <div className="encore-blob" style={{ background: `oklch(0.62 0.22 calc(${base} + 30))`, top: '-12%', left: '-25%' }} />
      <div className="encore-blob" style={{ background: `oklch(0.6 0.2 calc(${base} - 40))`, bottom: '-18%', right: '-30%', animationDelay: '-7s' }} />
    </div>
  );
}

export function EncoreStory({ encore, lib, yearPlaylist, onClose, onYear }: { encore: Encore; lib: EncoreLibrary; yearPlaylist: Playlist | undefined; onClose: () => void; onYear: (year: number) => void }) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const { play, togglePlayPause, isPlaying, currentTrack } = useMusicPlayer();
  const [index, setIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const [saving, setSaving] = useState(false);
  const [sharing, setSharing] = useState(false);
  const holdTimer = useRef<number | undefined>(undefined);
  const held = useRef(false);
  const pausedBeforeHold = useRef(false);

  const topTracks = (encore.topTracks ?? []).map((entry) => lib.track(entry.id)).filter((track): track is Track => track !== undefined);
  const has = {
    first: Boolean(encore.firstPlay && lib.track(encore.firstPlay.trackId)),
    genres: (encore.topGenres ?? []).some((g) => lib.genre(g.id)),
    artist: (encore.topArtists ?? []).some((a) => lib.artist(a.id)),
    track: topTracks.length > 0,
    album: (encore.topAlbums ?? []).some((a) => lib.album(a.id)),
    discovery: encore.newArtists > 0,
  };

  const openPlaylist = (playlistId: string) => navigate({ to: '/playlists/$playlistId', params: { playlistId } });

  const save = async () => {
    setSaving(true);
    try {
      const playlist = await encoreClient.savePlaylist({ year: encore.year, name: t('Encore.playlistName', { year: encore.year }), description: t('Encore.playlistDescription', { year: encore.year }) });
      try {
        await uploadPlaylistCover(playlist.id, await renderEncoreCover({ brand: t('Encore.brand'), year: encore.year, caption: t('Encore.coverCaption') }));
      } catch {
        toast.error(t('Encore.summary.coverError'));
      }
      openPlaylist(playlist.id);
    } catch {
      toast.error(t('Encore.summary.saveError'));
    } finally {
      setSaving(false);
    }
  };

  const share = async () => {
    setSharing(true);
    try {
      const blob = await renderEncoreImage({
        brand: t('Encore.brand'),
        year: encore.year,
        youAre: t('Encore.persona.youAre'),
        persona: t(`Encore.persona.${encore.persona}.name`),
        artistsLabel: t('Encore.summary.artists'),
        artists: (encore.topArtists ?? []).map((a) => lib.artist(a.id)?.name).filter((name): name is string => Boolean(name)),
        tracksLabel: t('Encore.summary.tracks'),
        tracks: topTracks.slice(0, 5).map((track) => ({ title: track.title, artist: lib.artistNames(track) })),
        minutesLabel: t('Encore.summary.minutes'),
        minutes: Math.round(encore.totalSeconds / 60).toLocaleString(i18n.language),
        genreLabel: t('Encore.summary.genre'),
        genre: encore.topGenres?.[0] ? lib.genre(encore.topGenres[0].id)?.name : undefined,
        footer: 'Melody Manager',
      });
      await shareEncoreImage(blob, `encore-${encore.year}.png`, t('Encore.shareTitle', { year: encore.year }));
    } catch {
      toast.error(t('Encore.summary.shareError'));
    } finally {
      setSharing(false);
    }
  };

  const candidates: (Slide | false)[] = [
    {
      id: 'intro',
      hue: null,
      duration: null,
      content: (
        <IntroSlide
          encore={encore}
          canSound={has.track}
          onStart={(withSound) => {
            if (withSound) {
              play(topTracks);
            }
            setIndex(1);
          }}
          onYear={onYear}
        />
      ),
    },
    { id: 'minutes', hue: 330, duration: 7000, content: <MinutesSlide encore={encore} lib={lib} /> },
    has.first && { id: 'first', hue: 15, duration: 7000, content: <FirstPlaySlide encore={encore} lib={lib} /> },
    has.genres && { id: 'genres', hue: 250, duration: 7000, content: <GenresSlide encore={encore} lib={lib} /> },
    has.artist && { id: 'artist', hue: 290, duration: 9000, content: <TopArtistSlide encore={encore} lib={lib} /> },
    has.track && { id: 'track', hue: 350, duration: 9000, content: <TopTrackSlide encore={encore} lib={lib} onPlay={() => play(topTracks.slice(0, 5))} /> },
    has.album && { id: 'album', hue: 200, duration: 7000, content: <TopAlbumSlide encore={encore} lib={lib} /> },
    has.discovery && { id: 'discovery', hue: 160, duration: 7000, content: <DiscoverySlide encore={encore} lib={lib} /> },
    { id: 'clock', hue: 265, duration: 7000, content: <ClockSlide encore={encore} lib={lib} /> },
    { id: 'rhythm', hue: 310, duration: 8000, content: <RhythmSlide encore={encore} lib={lib} /> },
    { id: 'persona', hue: 20, duration: 8000, content: <PersonaSlide encore={encore} lib={lib} /> },
    { id: 'summary', hue: null, duration: null, content: <SummarySlide encore={encore} lib={lib} hasPlaylist={yearPlaylist !== undefined} saving={saving} sharing={sharing} onPlaylist={yearPlaylist ? () => openPlaylist(yearPlaylist.id) : save} onShare={share} onReplay={() => setIndex(1)} /> },
  ];
  const slides = candidates.filter((slide): slide is Slide => slide !== false);

  const current = slides[Math.min(index, slides.length - 1)];
  const next = () => setIndex((i) => Math.min(i + 1, slides.length - 1));
  const previous = () => setIndex((i) => Math.max(i - 1, 0));

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'ArrowRight') {
        setIndex((i) => Math.min(i + 1, slides.length - 1));
      } else if (event.key === 'ArrowLeft') {
        setIndex((i) => Math.max(i - 1, 0));
      } else if (event.key === 'Escape') {
        onClose();
      } else if (event.key === ' ' && !(event.target instanceof HTMLButtonElement)) {
        event.preventDefault();
        setPaused((p) => !p);
      }
    };
    const onVisibility = () => document.hidden && setPaused(true);
    window.addEventListener('keydown', onKey);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      window.removeEventListener('keydown', onKey);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [slides.length, onClose]);

  const onPointerDown = (event: PointerEvent) => {
    if (event.target instanceof Element && event.target.closest('button, a')) {
      return;
    }

    held.current = false;
    holdTimer.current = window.setTimeout(() => {
      held.current = true;
      pausedBeforeHold.current = paused;
      setPaused(true);
    }, HOLD_TO_PAUSE_MS);
  };

  const endHold = () => {
    window.clearTimeout(holdTimer.current);
    if (!held.current) {
      return false;
    }

    held.current = false;
    setPaused(pausedBeforeHold.current);
    return true;
  };

  const onPointerUp = (event: PointerEvent<HTMLDivElement>) => {
    if (endHold() || (event.target instanceof Element && event.target.closest('button, a'))) {
      return;
    }

    const bounds = event.currentTarget.getBoundingClientRect();
    if (event.clientX < bounds.left + bounds.width * 0.3) {
      previous();
    } else {
      next();
    }
  };

  return (
    <EncoreStage hue={current.hue} onClose={onClose} label={t('Encore.title', { year: encore.year })}>
      <div className="absolute inset-x-0 top-0 z-20 flex gap-1 px-3 pt-1">
        {slides.map((slide, i) => (
          <button key={slide.id} type="button" onClick={() => setIndex(i)} aria-label={t('Encore.goTo', { number: i + 1, total: slides.length })} aria-current={i === index ? 'step' : undefined} className="group flex-1 cursor-pointer py-2">
            <div className="h-1 overflow-hidden rounded-full bg-white/25 transition-[height] group-hover:h-1.5">
              <div
                className="h-full origin-left bg-white"
                style={i < index || (i === index && slide.duration === null) ? undefined : i === index ? { animation: `encore-progress ${slide.duration}ms linear forwards`, animationPlayState: paused ? 'paused' : 'running' } : { transform: 'scaleX(0)' }}
                onAnimationEnd={i === index ? next : undefined}
              />
            </div>
          </button>
        ))}
      </div>
      <div className="absolute top-6 left-4 z-30 flex items-center gap-1">
        {current.duration !== null && (
          <button type="button" onClick={() => setPaused((p) => !p)} aria-label={paused ? t('Encore.resume') : t('Encore.pause')} className="rounded-full p-2 text-white/80 transition-colors hover:bg-white/15 hover:text-white">
            {paused ? <Play className="h-5 w-5" /> : <Pause className="h-5 w-5" />}
          </button>
        )}
        {currentTrack && (
          <button type="button" onClick={togglePlayPause} aria-label={isPlaying ? t('Encore.mute') : t('Encore.unmute')} className="rounded-full p-2 text-white/80 transition-colors hover:bg-white/15 hover:text-white">
            {isPlaying ? <Volume2 className="h-5 w-5" /> : <VolumeX className="h-5 w-5" />}
          </button>
        )}
      </div>
      <div key={current.id} className="relative z-10 flex h-full select-none flex-col justify-center overflow-y-auto px-7 pt-20 pb-10" onPointerDown={onPointerDown} onPointerUp={onPointerUp} onPointerCancel={endHold}>
        {current.content}
      </div>
    </EncoreStage>
  );
}
