import { ArrowLeft, ChevronRight, Globe2, Headphones, Library, Palette, ShieldCheck, UserRound } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { UserAvatar } from '@/components/atoms/user-avatar';
import { Button } from '@/components/ui/button';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useIsMobile } from '@/hooks/use-is-mobile';
import { cn } from '@/lib/utils';
import { AccountSettings, SecuritySettings } from './account-settings';
import { AppearanceSettings } from './appearance-settings';
import { LibrarySettings, PlaybackSettings, RegionSettings } from './preferences';

const sections = [
  { id: 'account', icon: UserRound, content: AccountSettings },
  { id: 'security', icon: ShieldCheck, content: SecuritySettings },
  { id: 'appearance', icon: Palette, content: AppearanceSettings },
  { id: 'playback', icon: Headphones, content: PlaybackSettings },
  { id: 'library', icon: Library, content: LibrarySettings },
  { id: 'region', icon: Globe2, content: RegionSettings },
] as const;

export function ProfilePage() {
  const { t } = useTranslation();
  const user = useAuthUser();
  const [selected, select] = useState<(typeof sections)[number] | null>(null);
  const { id, content: Content } = selected ?? sections[0];
  const themes = useNewFeature('profileThemes', id === 'appearance');
  const mobile = useIsMobile();
  const heading = useRef<HTMLHeadingElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (mobile) {
      (selected ? heading : trigger).current?.focus();
    }
  }, [mobile, selected]);
  return (
    <div className="grid max-w-[1120px] gap-6 md:grid-cols-[13rem_minmax(0,1fr)] lg:gap-9 xl:grid-cols-[15rem_minmax(0,1fr)] xl:pt-3">
      <aside className={cn('self-start md:sticky md:top-20 md:block', selected && 'hidden')}>
        <div className="flex items-center gap-3 px-2 py-4 md:pt-1">
          <UserAvatar user={user} className="size-12 ring-2 ring-primary-border ring-offset-2 ring-offset-background" />
          <div className="min-w-0">
            <div className="truncate font-semibold">{user.name || user.email}</div>
            <span className="text-xs text-muted-foreground">{user.role === 'admin' ? t('Admin.roleAdmin') : t('Admin.roleUser')}</span>
          </div>
        </div>
        <nav aria-label={t('ProfilePage.title')} className="grid gap-1 border-t pt-3">
          {sections.map((section) => (
            <button
              key={section.id}
              type="button"
              className={cn('profile-link flex items-center gap-3 px-3 py-3 rounded-md text-sm font-medium text-left hover:bg-muted md:py-2.5', section.id === id ? 'md:bg-primary-soft md:text-[var(--ink-accent)]' : 'md:text-muted-foreground hover:text-foreground')}
              aria-pressed={section.id === id}
              aria-label={t(`ProfilePage.sections.${section.id}`)}
              aria-description={section.id === 'appearance' && themes.isNew ? t('common.new') : undefined}
              onClick={(event) => {
                trigger.current = event.currentTarget;
                select(section);
              }}
            >
              <section.icon className="size-4 shrink-0" />
              {t(`ProfilePage.sections.${section.id}`)}
              {section.id === 'appearance' && themes.isNew && <NewBadge />}
              <ChevronRight className="ml-auto size-4 text-muted-foreground md:hidden" />
            </button>
          ))}
        </nav>
      </aside>
      <section className={cn('min-w-0 md:block', !selected && 'hidden')}>
        <div className="mb-4 flex items-center gap-2">
          <Button size="icon-sm" variant="outline" className="md:hidden" onClick={() => select(null)} aria-label={t('ProfilePage.back')}>
            <ArrowLeft />
          </Button>
          <h1 ref={heading} tabIndex={-1} className="text-2xl font-semibold tracking-tight">
            {t(`ProfilePage.sections.${id}`)}
          </h1>
        </div>
        <Content />
      </section>
    </div>
  );
}
