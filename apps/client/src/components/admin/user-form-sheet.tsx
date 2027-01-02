import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { HttpError } from 'universal-client';
import { z } from 'zod';
import { usersClient } from '@/clients/users.client';
import { userCollection } from '@/collections/user.collection';
import { FormSheet } from '@/components/ui/form-sheet';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useAuthUser } from '@/hooks/use-auth-user';
import type { User } from '@/shared';

const PASSWORD_MIN_LENGTH = 8;
const emailSchema = z.email();

interface Props {
  user?: User;
  onClose: () => void;
}

export function UserFormSheet({ user, onClose }: Props) {
  const { t } = useTranslation();
  const isSelf = useAuthUser().id === user?.id;
  const [name, setName] = useState(user?.name ?? '');
  const [email, setEmail] = useState(user?.email ?? '');
  const [role, setRole] = useState<User['role']>(user?.role ?? 'user');
  const [password, setPassword] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const nextName = name.trim();
  const nextEmail = email.trim();
  const profileChanged = nextName !== (user?.name ?? '') || role !== (user?.role ?? 'user');
  const emailChanged = nextEmail !== (user?.email ?? '');
  const invalidEmail = emailChanged && !!email && !emailSchema.safeParse(nextEmail).success;
  const tooShort = password.length > 0 && password.length < PASSWORD_MIN_LENGTH;
  const mismatch = confirmation.length > 0 && password !== confirmation;
  const valid = !!nextEmail && !invalidEmail && !tooShort && (!!user || (!!password && password === confirmation));
  const passwordHint = !user ? t('Admin.passwordHint') : isSelf ? t('Admin.passwordResetSelfWarning') : t('Admin.passwordResetHint');

  const save = async () => {
    try {
      if (!user) {
        await usersClient.createUser({ email: nextEmail, name: nextName, role, password });
      } else {
        if (emailChanged || password) {
          await usersClient.updateCredentials(user.id, { email: emailChanged ? nextEmail : undefined, password: password || undefined });
        }
        if (profileChanged) {
          await userCollection.update(user.id, (draft) => {
            draft.name = nextName;
            draft.role = role;
          }).isPersisted.promise;
        }
      }
    } catch (error) {
      const fallback = t(user ? 'Admin.userUpdateError' : 'Admin.createUserError');
      if (error instanceof HttpError) {
        const message = (error.body as { data?: { email?: { message?: unknown } } } | null)?.data?.email?.message;
        throw new Error(typeof message === 'string' && message ? message : fallback);
      }
      throw error instanceof Error ? error : new Error(fallback);
    }
    toast.success(t(user ? 'Admin.userUpdated' : 'Admin.userCreated', { name: nextName || nextEmail }));
  };

  return (
    <FormSheet
      title={user ? t('Admin.editUserTitle', { name: user.name || user.email }) : t('Admin.createUser')}
      description={t(user ? 'Admin.editUserDescription' : 'Admin.createUserDescription')}
      dirty={profileChanged || emailChanged || !!password || !!confirmation}
      valid={valid}
      submitLabel={user ? undefined : t('Admin.create')}
      onSubmit={save}
      onClose={onClose}
    >
      <div className="grid gap-2">
        <Label htmlFor="user-name">{t('Admin.name')}</Label>
        <Input id="user-name" value={name} onChange={(event) => setName(event.target.value)} autoComplete="off" />
      </div>
      <div className="grid gap-2">
        <Label htmlFor="user-email">{t('Admin.email')}</Label>
        <Input id="user-email" type="email" required value={email} onChange={(event) => setEmail(event.target.value)} autoComplete="off" aria-invalid={invalidEmail} />
        {invalidEmail && <p className="text-xs text-destructive">{t('forms.errors.email')}</p>}
      </div>
      <div className="grid gap-2">
        <Label htmlFor="user-role">{t('Admin.role')}</Label>
        <Select value={role} onValueChange={(next) => setRole(next as User['role'])} disabled={isSelf}>
          <SelectTrigger id="user-role" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent className="z-[250]">
            <SelectItem value="user">{t('Admin.roleUser')}</SelectItem>
            <SelectItem value="admin">{t('Admin.roleAdmin')}</SelectItem>
          </SelectContent>
        </Select>
        {isSelf && <p className="text-xs text-muted-foreground">{t('Admin.cannotChangeOwnRole')}</p>}
      </div>
      <div className="grid gap-2">
        <Label htmlFor="user-password">{t(user ? 'Admin.newPassword' : 'Admin.password')}</Label>
        <Input id="user-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={user ? t('Admin.newPasswordPlaceholder') : undefined} autoComplete="new-password" aria-invalid={tooShort} />
        <p className={tooShort ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'}>{tooShort ? t('Admin.passwordTooShort', { count: PASSWORD_MIN_LENGTH }) : passwordHint}</p>
      </div>
      {!user && (
        <div className="grid gap-2">
          <Label htmlFor="user-confirmation">{t('Admin.confirmPassword')}</Label>
          <Input id="user-confirmation" type="password" value={confirmation} onChange={(event) => setConfirmation(event.target.value)} autoComplete="new-password" aria-invalid={mismatch} />
          {mismatch && <p className="text-xs text-destructive">{t('Admin.passwordsMismatch')}</p>}
        </div>
      )}
    </FormSheet>
  );
}
