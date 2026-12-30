import { createFileRoute } from '@tanstack/react-router';
import { LibraryPage } from '@/components/library/library-page';
import { authGuard } from '@/lib/auth-guard';
import { libraryTabs } from '@/lib/preferences';
import type { LibraryTab } from '@/providers/ThemeProvider';

export interface LibrarySearch {
  source?: string;
  tab?: LibraryTab;
}

export const Route = createFileRoute('/library/')({
  beforeLoad: authGuard,
  validateSearch: (search: Record<string, unknown>): LibrarySearch => ({
    source: typeof search.source === 'string' && search.source !== 'all' ? search.source : undefined,
    tab: libraryTabs.find((tab) => tab === search.tab),
  }),
  component: RouteComponent,
});

function RouteComponent() {
  return <LibraryPage />;
}
