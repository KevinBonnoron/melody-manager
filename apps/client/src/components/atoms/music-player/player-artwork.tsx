import { Music2 } from 'lucide-react';

export function PlayerArtwork({ coverUrl, title }: { coverUrl?: string; title: string }) {
  return (
    <span className="player-art relative block shrink-0">
      {coverUrl ? (
        <img src={coverUrl} alt={title} className="size-full object-cover" />
      ) : (
        <span className="grid size-full place-items-center bg-gradient-to-br from-primary/20 to-accent/20 text-primary/60">
          <Music2 className="size-2/5" />
        </span>
      )}
    </span>
  );
}
