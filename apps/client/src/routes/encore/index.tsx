import { createFileRoute } from '@tanstack/react-router';
import { EncorePage } from '@/components/encore/encore-page';
import { authGuard } from '@/lib/auth-guard';

export const Route = createFileRoute('/encore/')({
  beforeLoad: authGuard,
  validateSearch: (search: Record<string, unknown>): { year?: number } => {
    const year = Number(search.year);
    return Number.isInteger(year) && year > 1970 ? { year } : {};
  },
  component: RouteComponent,
});

function RouteComponent() {
  const { year } = Route.useSearch();
  return <EncorePage year={year} />;
}
