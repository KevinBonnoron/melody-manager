import { createFileRoute, useRouter } from '@tanstack/react-router';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { AdminSettings } from '@/components/admin/admin-settings';
import { finishOpenRouter } from '@/components/ask-melody/openrouter';
import { adminGuard } from '@/lib/admin-guard';

export const Route = createFileRoute('/admin/settings')({
  beforeLoad: adminGuard,
  component: RouteComponent,
});

function RouteComponent() {
  const { t } = useTranslation();
  const router = useRouter();
  useEffect(() => {
    const params = new URLSearchParams(router.history.location.search);
    if (!params.has('code') && !params.has('error')) {
      return;
    }
    router.history.replace('/admin/settings');
    toast.promise(finishOpenRouter(params), {
      loading: t('AskMelody.connecting'),
      success: t('AskMelody.connected'),
      error: t('AskMelody.openRouterFailed'),
    });
  }, [router, t]);
  return <AdminSettings />;
}
