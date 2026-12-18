import { Preferences } from '@capacitor/preferences';
import { createFileRoute, redirect } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';
import { AuthLayout } from '@/components/auth/auth-layout';
import { CliApproval } from '@/components/auth/cli-approval';
import { LoginForm } from '@/components/auth/login-form';
import { isStandaloneClient } from '@/lib/client-target';
import { pb } from '@/lib/pocketbase';

export const Route = createFileRoute('/login')({
  validateSearch: (search: Record<string, unknown>): { cli?: number } => (search.cli === 1 ? { cli: 1 } : {}),
  beforeLoad: async ({ search }) => {
    if (isStandaloneClient) {
      const { value } = await Preferences.get({ key: 'serverUrl' });
      if (!value) {
        throw redirect({ to: '/setup' });
      }
    }

    if (pb.authStore.isValid && !search.cli) {
      throw redirect({ to: '/' });
    }
  },
  component: LoginPage,
});

function LoginPage() {
  const { t } = useTranslation();
  const cli = Route.useSearch().cli === 1;

  if (cli && pb.authStore.isValid) {
    return <CliApproval />;
  }

  return (
    <AuthLayout title={t('LoginPage.title')} description={t(cli ? 'CliApproval.signInDescription' : 'LoginPage.description')}>
      <LoginForm cli={cli} />
    </AuthLayout>
  );
}
