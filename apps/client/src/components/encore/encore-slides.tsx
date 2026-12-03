import { Compass, Disc3, Flame, Heart, ListMusic, Loader2, Moon, Music2, Play, Repeat, RotateCcw, Share2, Shuffle, Sunrise, User } from 'lucide-react';
import { type CSSProperties, type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';
import type { Encore, EncorePersona } from '@/shared';
import type { EncoreLibrary } from './use-encore-library';

const PERSONA_ICONS: Record<EncorePersona, typeof Moon> = {
  nightOwl: Moon,
  earlyBird: Sunrise,
  loyal: Heart,
  repeater: Repeat,
  explorer: Compass,
  devoted: Flame,
  eclectic: Shuffle,
};

const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const MONTHS = Array.from({ length: 12 }, (_, month) => month);

interface SlideProps {
  encore: Encore;
  lib: EncoreLibrary;
}

function delay(ms: number): CSSProperties {
  return { animationDelay: `${ms}ms` };
}

function useCountUp(target: number, duration = 1600) {
  const [value, setValue] = useState(0);
  useEffect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setValue(target);
      return;
    }

    let frame = 0;
    const start = performance.now();
    const tick = (now: number) => {
      const progress = Math.min(1, (now - start) / duration);
      setValue(Math.round(target * (1 - (1 - progress) ** 3)));
      if (progress < 1) {
        frame = requestAnimationFrame(tick);
      }
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [target, duration]);
  return value;
}

function formatSpan(seconds: number, language: string) {
  const hours = seconds / 3600;
  return hours >= 1 ? new Intl.NumberFormat(language, { style: 'unit', unit: 'hour', unitDisplay: 'long', maximumFractionDigits: 0 }).format(hours) : new Intl.NumberFormat(language, { style: 'unit', unit: 'minute', unitDisplay: 'long', maximumFractionDigits: 0 }).format(seconds / 60);
}

function formatDay(date: string, language: string, withWeekday = false) {
  return new Intl.DateTimeFormat(language, { day: 'numeric', month: 'long', ...(withWeekday ? { weekday: 'long' } : {}) }).format(new Date(`${date}T12:00:00`));
}

function Eyebrow({ children, at = 0 }: { children: ReactNode; at?: number }) {
  return (
    <p className="encore-rise text-xs font-semibold uppercase tracking-[0.3em] text-white/70" style={delay(at)}>
      {children}
    </p>
  );
}

function Cover({ src, alt, round, className, icon: Icon = Music2 }: { src?: string; alt: string; round?: boolean; className?: string; icon?: typeof Music2 }) {
  return <div className={cn('flex items-center justify-center overflow-hidden bg-white/15 shadow-2xl', round ? 'rounded-full' : 'rounded-xl', className)}>{src ? <img src={src} alt={alt} className="h-full w-full object-cover" /> : <Icon className="h-1/3 w-1/3 text-white/70" />}</div>;
}

interface RankItem {
  key: string;
  primary: string;
  secondary?: string;
  count: number;
}

function RankList({ items, at }: { items: RankItem[]; at: number }) {
  const { t } = useTranslation();
  return (
    <ol className="mt-6 space-y-2">
      {items.map((item, i) => (
        <li key={item.key} className="encore-rise flex items-center gap-3" style={delay(at + i * 120)}>
          <span className="w-5 text-right text-sm font-bold text-white/60">{i + 2}</span>
          <div className="min-w-0 flex-1">
            <p className="truncate font-semibold">{item.primary}</p>
            {item.secondary && <p className="truncate text-xs text-white/60">{item.secondary}</p>}
          </div>
          <span className="shrink-0 text-xs tabular-nums text-white/60">{t('Encore.plays', { count: item.count })}</span>
        </li>
      ))}
    </ol>
  );
}

export function IntroSlide({ encore, canSound, onStart, onYear }: { encore: Encore; canSound: boolean; onStart: (withSound: boolean) => void; onYear: (year: number) => void }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-1 flex-col items-center justify-center text-center">
      <Eyebrow>{t('Encore.brand')}</Eyebrow>
      <p className="encore-pop mt-2 text-[7rem] font-black leading-none tracking-tighter sm:text-[8.5rem]" style={delay(150)}>
        {encore.year}
      </p>
      <h1 className="encore-rise mt-4 text-2xl font-bold" style={delay(450)}>
        {t('Encore.intro.title')}
      </h1>
      <p className="encore-rise mt-2 max-w-xs text-white/75" style={delay(600)}>
        {t('Encore.intro.subtitle')}
      </p>
      <div className="encore-rise mt-10 flex w-full max-w-xs flex-col gap-3" style={delay(800)}>
        {canSound && (
          <button type="button" onClick={() => onStart(true)} className="flex items-center justify-center gap-2 rounded-full bg-white px-6 py-3 font-semibold text-black transition-transform hover:scale-[1.03]">
            <Play className="h-4 w-4 fill-current" />
            {t('Encore.intro.withSound')}
          </button>
        )}
        <button type="button" onClick={() => onStart(false)} className="rounded-full border border-white/40 px-6 py-3 font-semibold transition-colors hover:bg-white/10">
          {t('Encore.intro.silent')}
        </button>
      </div>
      {encore.years.length > 1 && (
        <div className="encore-fade mt-8 flex flex-wrap justify-center gap-2" style={delay(1000)}>
          {encore.years.map((year) => (
            <button key={year} type="button" onClick={() => onYear(year)} className={cn('rounded-full px-3 py-1 text-sm tabular-nums transition-colors', year === encore.year ? 'bg-white/25 font-semibold' : 'text-white/60 hover:text-white')}>
              {year}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export function MinutesSlide({ encore }: SlideProps) {
  const { t, i18n } = useTranslation();
  const minutes = Math.round(encore.totalSeconds / 60);
  const shown = useCountUp(minutes);
  const days = Math.floor(minutes / 1440);
  return (
    <div>
      <Eyebrow>{t('Encore.minutes.eyebrow')}</Eyebrow>
      <p className="encore-pop mt-4 text-7xl font-black tabular-nums tracking-tight sm:text-8xl" style={delay(200)}>
        {shown.toLocaleString(i18n.language)}
      </p>
      <p className="encore-rise text-2xl font-bold" style={delay(400)}>
        {t('Encore.minutes.unit')}
      </p>
      <p className="encore-rise mt-6 text-lg text-white/80" style={delay(1700)}>
        {days >= 1 ? t('Encore.minutes.days', { count: days }) : t('Encore.minutes.hours', { count: Math.max(1, Math.round(minutes / 60)) })}
      </p>
      <div className="encore-rise mt-10 grid grid-cols-3 gap-3" style={delay(2000)}>
        {[
          { value: encore.totalPlays, label: t('Encore.minutes.plays', { count: encore.totalPlays }) },
          { value: encore.uniqueTracks, label: t('Encore.minutes.tracks', { count: encore.uniqueTracks }) },
          { value: encore.uniqueArtists, label: t('Encore.minutes.artists', { count: encore.uniqueArtists }) },
        ].map((stat) => (
          <div key={stat.label} className="rounded-2xl bg-white/10 p-3 text-center">
            <p className="text-2xl font-bold tabular-nums">{stat.value.toLocaleString(i18n.language)}</p>
            <p className="text-xs text-white/70">{stat.label}</p>
          </div>
        ))}
      </div>
    </div>
  );
}

export function FirstPlaySlide({ encore, lib }: SlideProps) {
  const { t, i18n } = useTranslation();
  const first = encore.firstPlay;
  const track = first ? lib.track(first.trackId) : undefined;
  if (!first || !track) {
    return null;
  }

  const at = new Date(first.at);
  return (
    <div>
      <Eyebrow>{t('Encore.first.eyebrow')}</Eyebrow>
      <h2 className="encore-rise mt-4 text-3xl font-bold leading-tight" style={delay(200)}>
        {t('Encore.first.title', {
          date: new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'long' }).format(at),
          time: new Intl.DateTimeFormat(i18n.language, { hour: '2-digit', minute: '2-digit' }).format(at),
        })}
      </h2>
      <div className="encore-pop mt-10 flex items-center gap-4" style={delay(900)}>
        <Cover src={lib.trackCover(track)} alt={track.title} className="h-24 w-24 shrink-0" />
        <div className="min-w-0">
          <p className="text-xl font-bold leading-tight">{track.title}</p>
          <p className="truncate text-white/70">{lib.artistNames(track)}</p>
        </div>
      </div>
      <p className="encore-rise mt-8 text-white/75" style={delay(1500)}>
        {t('Encore.first.footer')}
      </p>
    </div>
  );
}

export function GenresSlide({ encore, lib }: SlideProps) {
  const { t } = useTranslation();
  const genres = (encore.topGenres ?? []).map((g) => ({ ...g, name: lib.genre(g.id)?.name })).filter((g): g is typeof g & { name: string } => Boolean(g.name));
  if (genres.length === 0) {
    return null;
  }

  const top = genres[0].count;
  return (
    <div>
      <Eyebrow>{t('Encore.genres.eyebrow')}</Eyebrow>
      <p className="encore-pop mt-4 break-words text-6xl font-black leading-none tracking-tight" style={delay(200)}>
        {genres[0].name}
      </p>
      <div className="mt-10 space-y-3">
        {genres.map((genre, i) => (
          <div key={genre.id} className="encore-rise" style={delay(600 + i * 150)}>
            <div className="mb-1 flex justify-between text-sm">
              <span className="font-semibold">{genre.name}</span>
              <span className="text-white/60">{t('Encore.plays', { count: genre.count })}</span>
            </div>
            <div className="h-2 overflow-hidden rounded-full bg-white/15">
              <div className="h-full rounded-full bg-white" style={{ width: `${(genre.count / top) * 100}%` }} />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

export function TopArtistSlide({ encore, lib }: SlideProps) {
  const { t, i18n } = useTranslation();
  const ranked = (encore.topArtists ?? []).filter((a) => lib.artist(a.id));
  if (ranked.length === 0) {
    return null;
  }

  const [first, ...rest] = ranked;
  const artist = lib.artist(first.id);
  return (
    <div>
      <Eyebrow>{t('Encore.artist.eyebrow')}</Eyebrow>
      <Cover src={lib.artistCover(first.id)} alt={artist?.name ?? ''} round icon={User} className="encore-pop mx-auto mt-6 h-40 w-40" />
      <p className="encore-rise mt-5 text-center text-4xl font-black leading-tight" style={delay(400)}>
        {artist?.name}
      </p>
      <p className="encore-rise mt-1 text-center text-white/75" style={delay(550)}>
        {t('Encore.artist.together', { plays: t('Encore.plays', { count: first.count }), time: formatSpan(first.seconds, i18n.language) })}
      </p>
      <RankList at={900} items={rest.map((a) => ({ key: a.id, primary: lib.artist(a.id)?.name ?? '', count: a.count }))} />
    </div>
  );
}

export function TopTrackSlide({ encore, lib, onPlay }: SlideProps & { onPlay: () => void }) {
  const { t, i18n } = useTranslation();
  const ranked = (encore.topTracks ?? []).filter((tr) => lib.track(tr.id)).slice(0, 5);
  const first = ranked[0];
  const track = first ? lib.track(first.id) : undefined;
  if (!first || !track) {
    return null;
  }

  return (
    <div>
      <Eyebrow>{t('Encore.track.eyebrow')}</Eyebrow>
      <div className="mt-6 flex items-end gap-4">
        <Cover src={lib.trackCover(track)} alt={track.title} className="encore-pop h-32 w-32 shrink-0" />
        <button type="button" onClick={onPlay} aria-label={t('Encore.track.play')} className="encore-fade mb-1 flex h-12 w-12 items-center justify-center rounded-full bg-white text-black transition-transform hover:scale-110" style={delay(700)}>
          <Play className="h-5 w-5 fill-current" />
        </button>
      </div>
      <p className="encore-rise mt-5 text-3xl font-black leading-tight" style={delay(400)}>
        {track.title}
      </p>
      <p className="encore-rise truncate text-white/75" style={delay(500)}>
        {lib.artistNames(track)}
      </p>
      <p className="encore-rise mt-2 text-sm text-white/75" style={delay(650)}>
        {t('Encore.track.since', { plays: t('Encore.plays', { count: first.count }), date: formatDay(first.firstPlayed, i18n.language) })}
      </p>
      <RankList
        at={900}
        items={ranked.slice(1).map((tr) => {
          const other = lib.track(tr.id);
          return { key: tr.id, primary: other?.title ?? '', secondary: other ? lib.artistNames(other) : undefined, count: tr.count };
        })}
      />
    </div>
  );
}

export function TopAlbumSlide({ encore, lib }: SlideProps) {
  const { t, i18n } = useTranslation();
  const first = (encore.topAlbums ?? []).find((a) => lib.album(a.id));
  const album = first ? lib.album(first.id) : undefined;
  if (!first || !album) {
    return null;
  }

  return (
    <div className="text-center">
      <Eyebrow>{t('Encore.album.eyebrow')}</Eyebrow>
      <div className="relative mx-auto mt-8 h-52 w-52">
        <div className="encore-vinyl absolute inset-0">
          <div className="encore-spin h-full w-full rounded-full shadow-2xl" style={{ background: 'repeating-radial-gradient(circle, #111 0 2px, #1d1d1d 2px 4px)' }}>
            <div className="absolute inset-[34%] rounded-full" style={{ background: 'oklch(0.6 0.2 calc(var(--hue) + 40))' }} />
          </div>
        </div>
        <Cover src={lib.albumCover(album.id)} alt={album.name} icon={Disc3} className="encore-pop relative h-full w-full" />
      </div>
      <p className="encore-rise mt-8 text-3xl font-black leading-tight" style={delay(900)}>
        {album.name}
      </p>
      <p className="encore-rise text-white/75" style={delay(1000)}>
        {lib.albumArtists(album)}
      </p>
      <p className="encore-rise mt-3 text-sm text-white/75" style={delay(1150)}>
        {t('Encore.artist.together', { plays: t('Encore.plays', { count: first.count }), time: formatSpan(first.seconds, i18n.language) })}
      </p>
    </div>
  );
}

export function DiscoverySlide({ encore, lib }: SlideProps) {
  const { t } = useTranslation();
  const shown = useCountUp(encore.newArtists, 1200);
  const discovery = encore.topDiscovery ? lib.artist(encore.topDiscovery.id) : undefined;
  return (
    <div>
      <Eyebrow>{t('Encore.discovery.eyebrow')}</Eyebrow>
      <p className="encore-pop mt-4 text-8xl font-black tabular-nums" style={delay(200)}>
        {shown}
      </p>
      <p className="encore-rise text-2xl font-bold" style={delay(400)}>
        {t('Encore.discovery.unit', { count: encore.newArtists })}
      </p>
      {discovery && encore.topDiscovery && (
        <div className="encore-rise mt-12" style={delay(1400)}>
          <p className="text-sm text-white/70">{t('Encore.discovery.best')}</p>
          <div className="mt-3 flex items-center gap-4">
            <Cover src={lib.artistCover(discovery.id)} alt={discovery.name} round icon={User} className="h-20 w-20 shrink-0" />
            <div className="min-w-0">
              <p className="truncate text-2xl font-bold">{discovery.name}</p>
              <p className="text-white/70">{t('Encore.plays', { count: encore.topDiscovery.count })}</p>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function hourMood(hour: number) {
  if (hour >= 22 || hour < 5) {
    return 'night';
  }

  if (hour < 12) {
    return 'morning';
  }

  return hour < 18 ? 'afternoon' : 'evening';
}

export function ClockSlide({ encore }: SlideProps) {
  const { t } = useTranslation();
  const max = Math.max(...encore.hours, 1);
  const peak = encore.hours.indexOf(Math.max(...encore.hours));
  return (
    <div className="text-center">
      <Eyebrow>{t('Encore.clock.eyebrow')}</Eyebrow>
      <svg viewBox="-120 -120 240 240" className="mx-auto mt-6 h-64 w-64" role="img" aria-label={t('Encore.clock.aria')}>
        {HOURS.map((hour) => {
          const count = encore.hours[hour];
          const angle = (hour / 24) * Math.PI * 2 - Math.PI / 2;
          const inner = 44;
          const outer = inner + 10 + (62 * count) / max;
          return <line key={hour} x1={Math.cos(angle) * inner} y1={Math.sin(angle) * inner} x2={Math.cos(angle) * outer} y2={Math.sin(angle) * outer} stroke="white" strokeOpacity={hour === peak ? 1 : 0.45} strokeWidth={7} strokeLinecap="round" className="encore-fade" style={delay(200 + hour * 40)} />;
        })}
        {[0, 6, 12, 18].map((hour) => {
          const angle = (hour / 24) * Math.PI * 2 - Math.PI / 2;
          return (
            <text key={hour} x={Math.cos(angle) * 30} y={Math.sin(angle) * 30 + 4} textAnchor="middle" fontSize="11" fill="white" fillOpacity={0.6}>
              {hour}
            </text>
          );
        })}
      </svg>
      <p className="encore-pop mt-2 text-6xl font-black tabular-nums" style={delay(1300)}>
        {String(peak).padStart(2, '0')}:00
      </p>
      <p className="encore-rise mt-2 text-lg text-white/80" style={delay(1500)}>
        {t(`Encore.clock.${hourMood(peak)}`)}
      </p>
    </div>
  );
}

export function RhythmSlide({ encore }: SlideProps) {
  const { t, i18n } = useTranslation();
  const day = encore.busiestDay;
  const streak = encore.longestStreak;
  const maxMonth = Math.max(...encore.months, 1);
  const peakMonth = encore.months.indexOf(Math.max(...encore.months));
  const monthLetter = new Intl.DateTimeFormat(i18n.language, { month: 'narrow' });
  return (
    <div>
      <Eyebrow>{t('Encore.rhythm.eyebrow')}</Eyebrow>
      {day && (
        <div className="encore-rise mt-4" style={delay(200)}>
          <p className="text-3xl font-black capitalize leading-tight">{formatDay(day.date, i18n.language, true)}</p>
          <p className="mt-1 text-white/75">{t('Encore.rhythm.busiest', { plays: t('Encore.plays', { count: day.plays }), time: formatSpan(day.seconds, i18n.language) })}</p>
        </div>
      )}
      {streak && streak.days > 1 && (
        <div className="encore-rise mt-8" style={delay(700)}>
          <p className="text-5xl font-black tabular-nums">{t('Encore.rhythm.streak', { count: streak.days })}</p>
          <p className="mt-1 text-white/75">{t('Encore.rhythm.streakRange', { start: formatDay(streak.start, i18n.language), end: formatDay(streak.end, i18n.language) })}</p>
        </div>
      )}
      <div className="mt-10 flex h-28 items-end gap-1.5">
        {MONTHS.map((month) => {
          const count = encore.months[month];
          return (
            <div key={month} className="encore-rise flex flex-1 flex-col items-center gap-1" style={delay(1100 + month * 60)}>
              <div className={cn('w-full rounded-t-md', month === peakMonth ? 'bg-white' : 'bg-white/35')} style={{ height: `${Math.max(4, (count / maxMonth) * 88)}px` }} />
              <span className="text-[10px] text-white/60">{monthLetter.format(new Date(encore.year, month, 1))}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function PersonaSlide({ encore }: SlideProps) {
  const { t } = useTranslation();
  const Icon = PERSONA_ICONS[encore.persona];
  return (
    <div className="text-center">
      <Eyebrow>{t('Encore.persona.eyebrow')}</Eyebrow>
      <div className="encore-pop mx-auto mt-8 flex h-32 w-32 items-center justify-center rounded-full bg-white/15 ring-8 ring-white/10" style={delay(200)}>
        <Icon className="h-14 w-14" />
      </div>
      <p className="encore-rise mt-8 text-lg text-white/80" style={delay(700)}>
        {t('Encore.persona.youAre')}
      </p>
      <p className="encore-pop text-5xl font-black leading-tight" style={delay(900)}>
        {t(`Encore.persona.${encore.persona}.name`)}
      </p>
      <p className="encore-rise mx-auto mt-4 max-w-xs text-white/80" style={delay(1300)}>
        {t(`Encore.persona.${encore.persona}.description`)}
      </p>
    </div>
  );
}

export function SummarySlide({ encore, lib, existing, saving, saved, sharing, onSave, onShare, onReplay }: SlideProps & { existing: boolean; saving: boolean; saved: boolean; sharing: boolean; onSave: () => void; onShare: () => void; onReplay: () => void }) {
  const { t, i18n } = useTranslation();
  const Icon = PERSONA_ICONS[encore.persona];
  const artists = (encore.topArtists ?? []).map((a) => lib.artist(a.id)?.name).filter(Boolean) as string[];
  const tracks = (encore.topTracks ?? [])
    .map((tr) => lib.track(tr.id))
    .filter((track) => track !== undefined)
    .slice(0, 5);
  const genre = encore.topGenres?.[0] ? lib.genre(encore.topGenres[0].id)?.name : undefined;
  return (
    <div className="flex flex-1 flex-col justify-center">
      <div className="encore-pop rounded-3xl bg-black/25 p-5 ring-1 ring-white/15 backdrop-blur-sm">
        <div className="flex items-center justify-between">
          <p className="text-xs font-semibold uppercase tracking-[0.3em] text-white/70">
            {t('Encore.brand')} {encore.year}
          </p>
          <span className="flex items-center gap-1.5 rounded-full bg-white/15 px-2.5 py-1 text-xs font-semibold">
            <Icon className="h-3.5 w-3.5" />
            {t(`Encore.persona.${encore.persona}.name`)}
          </span>
        </div>
        <div className="mt-5 grid grid-cols-2 gap-4">
          <div className="min-w-0">
            <p className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-white/60">{t('Encore.summary.artists')}</p>
            <ol className="space-y-1 text-sm">
              {artists.map((name, i) => (
                <li key={name} className="truncate">
                  <span className="mr-1.5 font-bold text-white/50">{i + 1}</span>
                  {name}
                </li>
              ))}
            </ol>
          </div>
          <div className="min-w-0">
            <p className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-white/60">{t('Encore.summary.tracks')}</p>
            <ol className="space-y-1 text-sm">
              {tracks.map((track, i) => (
                <li key={track.id} className="truncate">
                  <span className="mr-1.5 font-bold text-white/50">{i + 1}</span>
                  {track.title}
                </li>
              ))}
            </ol>
          </div>
        </div>
        <div className="mt-5 grid grid-cols-2 gap-4 border-t border-white/15 pt-4">
          <div>
            <p className="text-[11px] font-semibold uppercase tracking-wider text-white/60">{t('Encore.summary.minutes')}</p>
            <p className="text-2xl font-black tabular-nums">{Math.round(encore.totalSeconds / 60).toLocaleString(i18n.language)}</p>
          </div>
          {genre && (
            <div className="min-w-0">
              <p className="text-[11px] font-semibold uppercase tracking-wider text-white/60">{t('Encore.summary.genre')}</p>
              <p className="truncate text-2xl font-black">{genre}</p>
            </div>
          )}
        </div>
      </div>
      <div className="encore-rise mt-6 grid gap-2" style={delay(400)}>
        {tracks.length > 0 && (
          <button type="button" onClick={onSave} disabled={saving || saved} className="flex items-center justify-center gap-2 rounded-full bg-white px-5 py-3 font-semibold text-black transition-transform enabled:hover:scale-[1.02] disabled:opacity-70">
            {saving ? <Loader2 className="h-4 w-4 animate-spin" /> : <ListMusic className="h-4 w-4" />}
            {saved ? t('Encore.summary.saved') : existing ? t('Encore.summary.update') : t('Encore.summary.save')}
          </button>
        )}
        <div className="grid grid-cols-2 gap-2">
          <button type="button" onClick={onShare} disabled={sharing} className="flex items-center justify-center gap-2 rounded-full border border-white/40 px-4 py-3 text-sm font-semibold transition-colors hover:bg-white/10 disabled:opacity-70">
            {sharing ? <Loader2 className="h-4 w-4 animate-spin" /> : <Share2 className="h-4 w-4" />}
            {t('Encore.summary.share')}
          </button>
          <button type="button" onClick={onReplay} className="flex items-center justify-center gap-2 rounded-full border border-white/40 px-4 py-3 text-sm font-semibold transition-colors hover:bg-white/10">
            <RotateCcw className="h-4 w-4" />
            {t('Encore.summary.replay')}
          </button>
        </div>
      </div>
    </div>
  );
}
