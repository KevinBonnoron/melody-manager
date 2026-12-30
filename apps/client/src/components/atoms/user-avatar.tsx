import { UserRound } from 'lucide-react';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { config } from '@/lib/config';
import type { User } from '@/shared';

export function UserAvatar({ user, preview, className }: { user: User; preview?: string; className?: string }) {
  const url = preview ?? (user.avatar ? `${config.pb.url}/api/files/_pb_users_auth_/${user.id}/${user.avatar}` : undefined);
  const initials = user.name
    ?.trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0])
    .join('')
    .toUpperCase();
  return (
    <Avatar className={className} aria-hidden="true">
      {url && <AvatarImage src={url} alt="" className="object-cover" />}
      <AvatarFallback className="bg-gradient-to-br from-primary to-primary/65 text-primary-foreground font-medium">{initials || <UserRound className="size-1/2" />}</AvatarFallback>
    </Avatar>
  );
}
