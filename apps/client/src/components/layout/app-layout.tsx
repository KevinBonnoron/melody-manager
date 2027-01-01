import { Link, useLocation } from '@tanstack/react-router';
import { type ReactNode, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AskMelodyButton } from '@/components/ask-melody/ask-melody-button';
import { GlobalSearchButton } from '@/components/atoms/global-search-button';
import { MusicPlayer } from '@/components/atoms/music-player';
import { NowPlaying } from '@/components/atoms/music-player/now-playing';
import { NewBadge, useNewFeature } from '@/components/atoms/new-feature';
import { UserAvatar } from '@/components/atoms/user-avatar';
import { SidebarInset, SidebarProvider, SidebarTrigger } from '@/components/ui/sidebar';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { useAuthUser } from '@/hooks/use-auth-user';
import { LibraryIndexProvider } from '@/hooks/use-library-index';
import { useNowPlaying } from '@/hooks/use-now-playing';
import { cn } from '@/lib/utils';
import { TaskNotifications } from '../atoms/task-notifications';
import { EditorHost } from '../editor/editor-host';
import { ActivityTabs } from './activity-tabs';
import { AppSidebar } from './app-sidebar';
import { BottomNav } from './bottom-nav';
import { PageHeaderProvider, usePageHeaderValue } from './page-header';

interface AppLayoutProps {
  children: ReactNode;
}

const routeTitles: Record<string, { titleKey: string; descriptionKey: string }> = {
  '/': { titleKey: 'HomePage.title', descriptionKey: 'HomePage.description' },
  '/library': { titleKey: 'LibraryPage.title', descriptionKey: 'LibraryPage.description' },
  '/shares': { titleKey: 'SharesPage.title', descriptionKey: 'SharesPage.description' },
  '/history': { titleKey: 'AppSidebar.activity', descriptionKey: 'HistoryPage.description' },
  '/stats': { titleKey: 'AppSidebar.activity', descriptionKey: 'StatsPage.description' },
  '/admin/users': { titleKey: 'Admin.usersTitle', descriptionKey: 'Admin.usersDescription' },
  '/admin/settings': { titleKey: 'AdminSettings.title', descriptionKey: 'AdminSettings.description' },
  '/profile': { titleKey: 'ProfilePage.title', descriptionKey: 'ProfilePage.description' },
  '/search': { titleKey: 'SearchPage.title', descriptionKey: 'SearchPage.description' },
  '/sources': { titleKey: 'SourcesPage.title', descriptionKey: 'SourcesPage.description' },
};

export function AppLayout({ children }: AppLayoutProps) {
  const { track: currentTrack, isRemote } = useNowPlaying();
  const [nowPlayingOpen, setNowPlayingOpen] = useState(false);

  return (
    <Suspense fallback={null}>
      <LibraryIndexProvider>
        <SidebarProvider>
          <PageHeaderProvider>
            <AppSidebar />
            <SidebarInset className="min-w-0 px-3 md:px-4">
              <AppHeader />
              <div className={cn('flex-1 pt-3 md:pt-4', currentTrack || isRemote ? 'pb-36 md:pb-36' : 'pb-20 md:pb-8')}>
                <ActivityTabs />
                {children}
              </div>
            </SidebarInset>
            <BottomNav onExpand={() => setNowPlayingOpen(true)} />
            <MusicPlayer onExpand={() => setNowPlayingOpen(true)} />
            <GlobalSearchButton />
            <NowPlaying open={nowPlayingOpen} onClose={() => setNowPlayingOpen(false)} />
            <EditorHost />
          </PageHeaderProvider>
        </SidebarProvider>
      </LibraryIndexProvider>
    </Suspense>
  );
}

function AppHeader() {
  const { t } = useTranslation();
  const location = useLocation();
  const routeInfo = routeTitles[location.pathname] || routeTitles[location.pathname.replace(/\/$/, '')];
  const pageHeader = usePageHeaderValue();
  const title = routeInfo ? t(routeInfo.titleKey) : pageHeader?.title;
  const description = routeInfo ? t(routeInfo.descriptionKey) : pageHeader?.description;

  return (
    <header className="flex h-16 shrink-0 items-center justify-between gap-2 sticky top-0 z-20 overflow-hidden bg-gradient-to-b from-background to-background/80 backdrop-blur-[20px] border-b border-border">
      <div className="flex items-center gap-2 min-w-0">
        <SidebarTrigger className="shrink-0 md:hidden" />
        {title && (
          <div className="min-w-0">
            <h2 className="text-[19px] font-semibold tracking-[-0.015em] leading-tight truncate">{title}</h2>
            {description && <p className="text-xs text-muted-foreground hidden sm:block truncate">{description}</p>}
          </div>
        )}
      </div>
      <div className="flex items-center gap-2 shrink-0">
        <AskMelodyButton />
        <TaskNotifications />
        <ThemeToggle />
        <ProfileAvatarLink />
      </div>
    </header>
  );
}

function ProfileAvatarLink() {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { isNew } = useNewFeature('profileThemes');

  return (
    <Link to="/profile" className="relative md:hidden" aria-label={user?.name || t('ProfilePage.title')} aria-description={isNew ? t('common.new') : undefined}>
      <UserAvatar user={user} className="size-7 text-[10px]" />
      {isNew && <NewBadge dot />}
    </Link>
  );
}
