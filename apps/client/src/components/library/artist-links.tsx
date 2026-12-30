import { Link } from '@tanstack/react-router';
import type { Artist } from '@/shared';

export function ArtistLinks({ artists }: { artists: Artist[] }) {
  return artists.map((artist, index) => (
    <span key={artist.id}>
      {index > 0 && ', '}
      <Link to="/artists/$artistId" params={{ artistId: artist.id }} onClick={(event) => event.stopPropagation()}>
        {artist.name}
      </Link>
    </span>
  ));
}
