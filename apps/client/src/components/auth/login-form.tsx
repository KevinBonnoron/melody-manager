import { Link, useNavigate } from '@tanstack/react-router';
import { KeyRound } from 'lucide-react';
import { useAuth } from 'pocketbase-react-hooks';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { z } from 'zod';
import { OIDC_PROVIDER, useOidcProvider } from '@/hooks/use-oidc-provider';
import { useRegistrationAllowed } from '@/hooks/use-registration-allowed';
import { useAppForm } from '@/lib/forms';
import { pb } from '@/lib/pocketbase';
import { Button } from '../ui/button';

export function LoginForm({ cli = false }: { cli?: boolean }) {
  const registrationAllowed = useRegistrationAllowed();
  const oidcProvider = useOidcProvider();
  const { t } = useTranslation();
  const { signIn } = useAuth();
  const navigate = useNavigate();
  const done = () => {
    toast.success(t('LoginForm.success'));
    window.location.replace(cli ? '/login?cli=1' : '/');
  };

  // Not async: the SDK opens its popup synchronously, which Safari only allows
  // straight from the click.
  const signInWithOidc = () => {
    pb.collection('users')
      .authWithOAuth2({ provider: OIDC_PROVIDER })
      .then(done)
      .catch((error) => toast.error(t(oidcErrorKey(error))));
  };
  const form = useAppForm({
    defaultValues: {
      email: '',
      password: '',
    },
    onSubmit: async ({ value }) => {
      try {
        const user = await signIn.email(value.email, value.password);
        if (!user) {
          toast.error(t('LoginForm.error'));
          return;
        }

        done();
      } catch (error) {
        toast.error(t(isUnreachable(error) ? 'LoginForm.unreachable' : 'LoginForm.error'));
      }
    },
    validators: {
      onSubmit: z.object({
        email: z.string().email(t('forms.errors.email')),
        password: z.string().min(8, t('forms.errors.minLength', { length: 8 })),
      }),
    },
  });

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    form.handleSubmit(e);
  }

  return (
    <form onSubmit={handleSubmit} className="space-y-4" noValidate>
      <form.AppField name="email">{(field) => <field.EmailField label={t('SignInForm.email.label')} placeholder={t('SignInForm.email.placeholder')} autoComplete="off" {...field} />}</form.AppField>
      <form.AppField name="password">
        {(field) => (
          <field.PasswordField
            label={t('SignInForm.password.label')}
            labelAction={
              <Button variant="link" size="sm" tabIndex={-1} onClick={() => navigate({ to: '/reset-password' })}>
                {t('SignInForm.forgotPassword.label')}
              </Button>
            }
            placeholder={t('SignInForm.password.placeholder')}
            autoComplete="new-password"
            {...field}
          />
        )}
      </form.AppField>

      <form.AppForm>
        <form.SubmitButton label={t('SignInForm.submit.label')} />
      </form.AppForm>

      {oidcProvider && (
        <>
          <div className="flex items-center gap-3 text-xs uppercase text-muted-foreground">
            <span className="h-px flex-1 bg-border" />
            {t('SignInForm.or')}
            <span className="h-px flex-1 bg-border" />
          </div>
          <Button type="button" variant="outline" className="w-full" onClick={signInWithOidc}>
            <KeyRound className="h-4 w-4" />
            {t('SignInForm.oidc', { provider: oidcProvider })}
          </Button>
        </>
      )}

      {registrationAllowed && (
        <p className="text-center text-sm text-muted-foreground">
          {t('SignInForm.dontHaveAccount')}{' '}
          <Link to="/register" className="text-primary hover:underline">
            {t('SignInForm.signUp.label')}
          </Link>
        </p>
      )}
    </form>
  );
}

function oidcErrorKey(error: unknown): string {
  const { status, response } = (error ?? {}) as { status?: number; response?: { data?: { email?: { code?: string } } } };
  if (response?.data?.email?.code === 'validation_email_not_verified') {
    return 'LoginForm.oidc.emailNotVerified';
  }
  if (status === 403) {
    return 'LoginForm.oidc.registrationDisabled';
  }
  return 'LoginForm.oidc.error';
}

function isUnreachable(error: unknown): boolean {
  const status = (error as { status?: number } | null)?.status;
  return !status || status === 0;
}
