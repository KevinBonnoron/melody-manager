import { Camera, KeyRound, Pencil } from 'lucide-react';
import { ClientResponseError } from 'pocketbase';
import { useAuth } from 'pocketbase-react-hooks';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { UserAvatar } from '@/components/atoms/user-avatar';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { useAuthUser } from '@/hooks/use-auth-user';
import { useDateFormatter } from '@/hooks/use-date-formatter';
import { pb } from '@/lib/pocketbase';
import { SessionSecurity } from './session-security';

export function AccountSettings() {
  const user = useAuthUser();
  const { t } = useTranslation();
  const formatDate = useDateFormatter();
  const [editing, setEditing] = useState(false);
  return (
    <Card className="gap-4 p-5">
      <dl className="divide-y text-sm">
        {[
          [t('ProfilePage.name'), user.name],
          [t('Admin.email'), user.email],
          [t('Admin.memberSince'), formatDate(user.created)],
        ].map(([label, value]) => (
          <div key={label} className="flex flex-wrap justify-between gap-2 py-4 first:pt-0">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="font-medium break-all">{value || '—'}</dd>
          </div>
        ))}
      </dl>
      <Button className="self-start" onClick={() => setEditing(true)}>
        <Pencil />
        {t('ProfilePage.edit')}
      </Button>
      {editing && <IdentitySheet onClose={() => setEditing(false)} />}
    </Card>
  );
}

function IdentitySheet({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const [name, setName] = useState(user.name);
  const [avatar, setAvatar] = useState<File>();
  const [preview, setPreview] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!avatar) {
      return;
    }
    const url = URL.createObjectURL(avatar);
    setPreview(url);
    return () => URL.revokeObjectURL(url);
  }, [avatar]);
  const submit = async () => {
    try {
      await pb.collection('users').update(user.id, { name: name.trim(), avatar });
      toast.success(t('ProfilePage.updated'));
    } catch {
      throw new Error(t('ProfilePage.updateError'));
    }
  };
  return (
    <FormSheet title={t('ProfilePage.edit')} dirty={name.trim() !== user.name || !!avatar} valid={!!name.trim()} onClose={onClose} onSubmit={submit}>
      <div className="flex items-center gap-4">
        <UserAvatar user={user} preview={preview} className="size-16 text-xl" />
        <Button variant="outline" onClick={() => input.current?.click()}>
          <Camera />
          {t('ProfilePage.photo')}
        </Button>
        <input
          type="file"
          ref={input}
          hidden
          accept="image/*"
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file) {
              setAvatar(file);
            }
          }}
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="name">{t('ProfilePage.name')}</Label>
        <Input autoComplete="name" id="name" value={name} onChange={(event) => setName(event.target.value)} required />
      </div>
    </FormSheet>
  );
}

export function SecuritySettings() {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  return (
    <div className="space-y-4">
      <Button variant="outline" onClick={() => setEditing(true)}>
        <KeyRound />
        {t('ProfilePage.changePassword')}
      </Button>
      <SessionSecurity />
      {editing && <PasswordSheet onClose={() => setEditing(false)} />}
    </div>
  );
}

function PasswordSheet({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const user = useAuthUser();
  const { signIn } = useAuth();
  const [oldPassword, setOldPassword] = useState('');
  const [password, setPassword] = useState('');
  const [passwordConfirm, setPasswordConfirm] = useState('');
  const submit = async () => {
    try {
      await pb.collection('users').update(user.id, { oldPassword, password, passwordConfirm });
      await signIn.email(user.email, password);
      toast.success(t('ProfilePage.passwordUpdated'));
    } catch (error) {
      const invalid = error instanceof ClientResponseError && error.response.data?.oldPassword?.code === 'validation_invalid_old_password';
      throw new Error(t(invalid ? 'ProfilePage.invalidOldPassword' : 'ProfilePage.passwordUpdateError'));
    }
  };
  const mismatch = passwordConfirm !== password;
  return (
    <FormSheet title={t('ProfilePage.changePassword')} submitLabel={t('ProfilePage.updatePassword')} dirty={!!(oldPassword || password || passwordConfirm)} valid={!!oldPassword && password.length >= 8 && !mismatch} onSubmit={submit} onClose={onClose}>
      <div className="space-y-2">
        <Label htmlFor="oldPassword">{t('ProfilePage.currentPassword')}</Label>
        <Input id="oldPassword" autoComplete="current-password" type="password" value={oldPassword} onChange={(event) => setOldPassword(event.target.value)} required />
      </div>
      <div className="space-y-2">
        <Label htmlFor="newPassword">{t('ProfilePage.newPassword')}</Label>
        <Input id="newPassword" autoComplete="new-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} minLength={8} required />
        <p className="text-xs text-muted-foreground">{t('Admin.passwordHint')}</p>
      </div>
      <div className="space-y-2">
        <Label htmlFor="confirmPassword">{t('ProfilePage.confirmPassword')}</Label>
        <Input id="confirmPassword" autoComplete="new-password" type="password" value={passwordConfirm} onChange={(event) => setPasswordConfirm(event.target.value)} required />
        {passwordConfirm && mismatch && (
          <p role="alert" className="text-xs text-destructive">
            {t('ProfilePage.passwordsMismatch')}
          </p>
        )}
      </div>
    </FormSheet>
  );
}
