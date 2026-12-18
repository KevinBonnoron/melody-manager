import { Link } from '@tanstack/react-router';
import { ClientResponseError } from 'pocketbase';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AuthLayout } from '@/components/auth/auth-layout';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { pb } from '@/lib/pocketbase';

export function CliApproval() {
  const { t } = useTranslation();
  const [code, setCode] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<'invalid' | 'sessionExpired' | 'error' | null>(null);
  const [approved, setApproved] = useState(false);
  const user = pb.authStore.record;

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (submitting) {
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await pb.send('/api/auth/cli/approve', {
        method: 'POST',
        body: { userCode: code },
      });
      setApproved(true);
    } catch (error) {
      const status = error instanceof ClientResponseError ? error.status : 0;
      setError(status === 401 ? 'sessionExpired' : status === 400 ? 'invalid' : 'error');
    } finally {
      setSubmitting(false);
    }
  }

  if (approved) {
    return (
      <AuthLayout title={t('CliApproval.successTitle')} description={t('CliApproval.successDescription')}>
        <Button asChild className="w-full">
          <Link to="/">{t('CliApproval.library')}</Link>
        </Button>
      </AuthLayout>
    );
  }

  return (
    <AuthLayout title={t('CliApproval.title')} description={t('CliApproval.description')}>
      <div className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('CliApproval.identity', { identity: user?.email || user?.name })}</p>
        <p className="text-sm font-medium">{t('CliApproval.warning')}</p>
        <p className="text-sm text-muted-foreground">{t('CliApproval.lifetime')}</p>
        {error === 'sessionExpired' ? (
          <div className="space-y-4">
            <p role="alert" className="text-sm text-destructive">
              {t('CliApproval.sessionExpired')}
            </p>
            <Button asChild className="w-full">
              <a href="/login?cli=1">{t('CliApproval.signIn')}</a>
            </Button>
          </div>
        ) : (
          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="grid gap-3">
              <Label htmlFor="cli-code">{t('CliApproval.code')}</Label>
              <Input id="cli-code" value={code} onChange={(event) => setCode(event.target.value)} placeholder="XXXX-XXXX" autoComplete="off" required aria-invalid={error === 'invalid'} aria-describedby={error ? 'cli-error' : undefined} />
            </div>
            {error && (
              <p id="cli-error" role="alert" className="text-sm text-destructive">
                {t(`CliApproval.${error}`)}
              </p>
            )}
            <Button type="submit" disabled={submitting} className="w-full">
              {t(submitting ? 'CliApproval.approving' : 'CliApproval.approve')}
            </Button>
          </form>
        )}
        <Button variant="outline" asChild className="w-full">
          <Link to="/">{t('CliApproval.cancel')}</Link>
        </Button>
      </div>
    </AuthLayout>
  );
}
