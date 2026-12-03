export type EncorePersona = 'nightOwl' | 'earlyBird' | 'loyal' | 'repeater' | 'explorer' | 'devoted' | 'eclectic';

export interface EncoreCount {
  id: string;
  count: number;
  seconds: number;
}

export interface EncoreTrack extends EncoreCount {
  firstPlayed: string;
}

export interface Encore {
  year: number;
  years: number[];
  totalPlays: number;
  totalSeconds: number;
  uniqueTracks: number;
  uniqueArtists: number;
  uniqueAlbums: number;
  topTracks: EncoreTrack[] | null;
  topArtists: EncoreCount[] | null;
  topAlbums: EncoreCount[] | null;
  topGenres: EncoreCount[] | null;
  newArtists: number;
  topDiscovery: EncoreCount | null;
  firstPlay: { trackId: string; at: string } | null;
  months: number[];
  hours: number[];
  weekdays: number[];
  busiestDay: { date: string; plays: number; seconds: number } | null;
  longestStreak: { days: number; start: string; end: string } | null;
  persona: EncorePersona;
}
