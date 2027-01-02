import { createFileRoute, useRouter } from '@tanstack/react-router';
import { useEffect } from 'react';
import { AdminSettings } from '@/components/admin/admin-settings';
import { finishOpenRouter } from '@/components/ask-melody/openrouter';
import { adminGuard } from '@/lib/admin-guard';

export const Route = createFileRoute('/admin/settings')({
  beforeLoad: adminGuard,
  component: RouteComponent,
});

function RouteComponent() {
  const router = useRouter();
  useEffect(() => {
    const params = new URLSearchParams(router.history.location.search);
    const attempt = params.get('openrouter');
    if (attempt) {
      router.history.replace('/admin/settings');
      finishOpenRouter(attempt, params);
    }
  }, [router]);
  return <AdminSettings />;
}
