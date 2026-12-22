import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { configClient } from '@/clients/config.client';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { config } from '@/lib/config';
import type { OidcSettings, OidcSettingsUpdate } from '@/shared';

const REDIRECT_URL = `${config.pb.url}/api/oauth2-redirect`;

type Form = Required<OidcSettingsUpdate>;

function toForm(settings: OidcSettings): Form {
  return { enabled: settings.enabled, displayName: settings.displayName, issuer: settings.issuer, clientId: settings.clientId, clientSecret: '' };
}

function saveErrorKey(error: unknown): string {
  const data = error instanceof HttpError ? (error.body as { data?: Record<string, { code?: string }> } | null)?.data : undefined;
  const codes = Object.values(data ?? {}).map((field) => field?.code);
  if (codes.includes('validation_oidc_discovery_failed')) {
    return 'AdminSettings.oidc.discoveryFailed';
  }
  if (codes.includes('validation_required')) {
    return 'AdminSettings.oidc.incomplete';
  }
  return 'AdminSettings.saveError';
}

interface Props {
  registrationAllowed: boolean;
  onRegistrationChange: (allowed: boolean) => void;
}

export function AdminOidcSettings({ registrationAllowed, onRegistrationChange }: Props) {
  const { t } = useTranslation();
  const id = useId();
  const [saved, setSaved] = useState<OidcSettings | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    configClient
      .oidc()
      .then((settings) => {
        if (!cancelled) {
          setSaved(settings);
          setForm(toForm(settings));
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  if (!saved || !form) {
    return null;
  }

  const set = (patch: Partial<Form>) => setForm({ ...form, ...patch });

  const save = async () => {
    setSaving(true);
    try {
      const settings = await configClient.updateOidc({
        enabled: form.enabled,
        displayName: form.displayName.trim(),
        issuer: form.issuer.trim(),
        clientId: form.clientId.trim(),
        clientSecret: form.clientSecret || undefined,
      });
      setSaved(settings);
      setForm(toForm(settings));
      toast.success(t('AdminSettings.saved'));
    } catch (error) {
      console.error(error);
      toast.error(t(saveErrorKey(error)));
    } finally {
      setSaving(false);
    }
  };

  const changed = form.enabled !== saved.enabled || (form.enabled && (form.displayName !== saved.displayName || form.issuer !== saved.issuer || form.clientId !== saved.clientId || form.clientSecret !== ''));
  const incomplete = form.enabled && (form.issuer.trim() === '' || form.clientId.trim() === '' || (!saved.hasSecret && form.clientSecret === ''));

  return (
    <div className="overflow-hidden rounded-xl border">
      <div className="flex items-center justify-between gap-4 bg-card p-4">
        <div className="min-w-0">
          <div className="text-sm font-medium">{t('AdminSettings.oidc.title')}</div>
          <p className="mt-0.5 text-[12.5px] text-muted-foreground">{t('AdminSettings.oidc.description')}</p>
        </div>
        <Switch checked={form.enabled} onCheckedChange={(enabled) => set({ enabled })} aria-label={t('AdminSettings.oidc.title')} />
      </div>

      {form.enabled && (
        <div className="space-y-4 border-t bg-card p-4">
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-issuer`}>{t('AdminSettings.oidc.issuer')}</Label>
            <Input id={`${id}-issuer`} className="font-mono" value={form.issuer} onChange={(event) => set({ issuer: event.target.value })} placeholder="https://auth.example.com/" spellCheck={false} />
            <p className="text-[12px] text-muted-foreground">{t('AdminSettings.oidc.issuerHint')}</p>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-client-id`}>{t('AdminSettings.oidc.clientId')}</Label>
            <Input id={`${id}-client-id`} className="font-mono" value={form.clientId} onChange={(event) => set({ clientId: event.target.value })} spellCheck={false} autoComplete="off" />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-client-secret`}>{t('AdminSettings.oidc.clientSecret')}</Label>
            <Input id={`${id}-client-secret`} type="password" className="font-mono" value={form.clientSecret} onChange={(event) => set({ clientSecret: event.target.value })} placeholder={saved.hasSecret ? t('AdminSettings.oidc.secretKept') : ''} autoComplete="new-password" />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-display-name`}>{t('AdminSettings.oidc.displayName')}</Label>
            <Input id={`${id}-display-name`} value={form.displayName} onChange={(event) => set({ displayName: event.target.value })} placeholder="SSO" />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-redirect`}>{t('AdminSettings.oidc.redirectUrl')}</Label>
            <Input id={`${id}-redirect`} className="font-mono" value={REDIRECT_URL} readOnly onFocus={(event) => event.target.select()} />
            <p className="text-[12px] text-muted-foreground">{t('AdminSettings.oidc.redirectUrlHint')}</p>
          </div>
        </div>
      )}

      {changed && (
        <div className="flex justify-end border-t bg-card p-4">
          <Button onClick={save} disabled={saving || incomplete}>
            {t('AdminSettings.oidc.save')}
          </Button>
        </div>
      )}

      {saved.enabled && (
        <div className="flex items-center justify-between gap-4 border-t bg-card p-4">
          <div className="min-w-0">
            <div className="text-sm font-medium">{t('AdminSettings.oidc.registration.title')}</div>
            <p className="mt-0.5 text-[12.5px] text-muted-foreground">{t('AdminSettings.oidc.registration.description')}</p>
          </div>
          <Switch checked={registrationAllowed} onCheckedChange={onRegistrationChange} aria-label={t('AdminSettings.oidc.registration.title')} />
        </div>
      )}
    </div>
  );
}
