import { createRootRoute, Outlet, useLocation } from '@tanstack/react-router';
import { PocketBaseProvider } from 'pocketbase-react-hooks';
import { Toaster } from 'sonner';
import { NewVersion } from '@/components/atoms/new-version';
import { AppLayout } from '@/components/layout/app-layout';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { TooltipProvider } from '@/components/ui/tooltip';
import { MusicPlayerProvider } from '@/contexts/music-player-context';
import { TaskProvider } from '@/contexts/task-context';
import { isStandaloneClient } from '@/lib/client-target';
import { pb } from '@/lib/pocketbase';
import { LanguageProvider } from '@/providers/LanguageProvider';
import { ThemeProvider } from '@/providers/ThemeProvider';

function RootComponent() {
  const location = useLocation();
  const isAuthPage = location.pathname.startsWith('/login') || location.pathname.startsWith('/register') || location.pathname.startsWith('/reset-password') || location.pathname.startsWith('/setup') || location.pathname.startsWith('/onboarding');
  const showAppLayout = !isAuthPage && pb.authStore.isValid;
  const page = showAppLayout ? (
    <AppLayout>
      <Outlet />
    </AppLayout>
  ) : (
    <div className="relative min-h-screen">
      <div className="absolute top-4 right-4 z-50">
        <ThemeToggle />
      </div>
      <Outlet />
    </div>
  );

  return (
    <PocketBaseProvider pocketBase={pb}>
      <LanguageProvider>
        <ThemeProvider defaultTheme="dark" storageKey="melody-manager-theme">
          <TooltipProvider>
            {pb.authStore.isValid && location.pathname !== '/login' ? (
              <TaskProvider>
                <MusicPlayerProvider>{page}</MusicPlayerProvider>
              </TaskProvider>
            ) : (
              page
            )}
            {/* The app shells ship their own build; a service worker would only stand between them and it. */}
            {!isStandaloneClient && <NewVersion />}
            <Toaster />
          </TooltipProvider>
        </ThemeProvider>
      </LanguageProvider>
    </PocketBaseProvider>
  );
}

export const Route = createRootRoute({
  component: RootComponent,
});
