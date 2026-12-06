import { type ChangeEvent, type FormEvent, useState } from 'react';
import {
  useChangePassword,
  useDeleteAvatar,
  useUpdateProfile,
  useUploadAvatar,
} from '../../api/kagami/auth.ts';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { UserAvatar } from '../../components/UserAvatar.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import { squareImage } from '../../lib/squareImage.ts';
import { roleLabel, useCurrentUser } from '../auth/currentUser.ts';
import { displayNameError, passwordError } from '../settings/userRules.ts';

/** アカウント設定。プロフィール・パスワード（ログアウトは右上のユーザーメニューにある） */
export const AccountPage = () => {
  const user = useCurrentUser();
  return (
    <SettingsPage title={t('account.title')} description={t('account.description')}>
      <ProfileForm />
      <PasswordForm />
      <SettingsPanel title={t('account.info')}>
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
          <dt className="text-muted-foreground">{t('account.loginName')}</dt>
          <dd className="m-0 font-medium">{user.name}</dd>
          <dt className="text-muted-foreground">{t('account.role')}</dt>
          <dd className="m-0 font-medium">{roleLabel(user.role)}</dd>
        </dl>
      </SettingsPanel>
    </SettingsPage>
  );
};

const ProfileForm = () => {
  const user = useCurrentUser();
  const updateProfile = useUpdateProfile();
  const uploadAvatar = useUploadAvatar();
  const deleteAvatar = useDeleteAvatar();
  const [displayName, setDisplayName] = useState(user.displayName);
  const [imageError, setImageError] = useState<string>();
  const nameError = displayNameError(displayName);
  const error =
    imageError ??
    updateProfile.error?.message ??
    uploadAvatar.error?.message ??
    deleteAvatar.error?.message;

  const pickImage = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setImageError(undefined);
    try {
      uploadAvatar.mutate(await squareImage(file));
    } catch (err) {
      setImageError(err instanceof Error ? err.message : String(err));
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (nameError) return;
    updateProfile.mutate({ displayName });
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('account.profile')}
        description={t('account.profile.description')}
        footer={
          <>
            {updateProfile.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">{t('account.saved')}</span>
            )}
            <Button type="submit" disabled={nameError !== undefined || updateProfile.isPending}>
              {t('account.save')}
            </Button>
          </>
        }
      >
        <div className="flex flex-wrap items-center gap-5">
          <UserAvatar person={user} size={88} />
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{t('account.avatar')}</span>
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" asChild>
                <label className="cursor-pointer">
                  {t('account.avatar.pick')}
                  <input type="file" accept="image/*" className="sr-only" onChange={pickImage} />
                </label>
              </Button>
              {user.avatarVersion > 0 && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={deleteAvatar.isPending}
                  onClick={() => deleteAvatar.mutate()}
                >
                  {t('account.avatar.reset')}
                </Button>
              )}
            </div>
          </div>
        </div>
        <div className="flex max-w-sm flex-col gap-2">
          <Label htmlFor="display-name">{t('account.displayName')}</Label>
          <Input
            id="display-name"
            value={displayName}
            placeholder={user.name}
            aria-invalid={nameError ? true : undefined}
            onChange={(e) => setDisplayName(e.target.value)}
          />
          <p className="m-0 text-xs text-muted-foreground">{t('account.displayName.hint')}</p>
          {nameError && <p className="error m-0 text-sm">{nameError}</p>}
        </div>
        {error && <p className="error m-0">{error}</p>}
      </SettingsPanel>
    </form>
  );
};

const PasswordForm = () => {
  const changePassword = useChangePassword();
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const pwError = newPassword === '' ? undefined : passwordError(newPassword);
  const ready = currentPassword !== '' && newPassword !== '' && !pwError;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    changePassword.mutate(
      { currentPassword, newPassword },
      {
        onSuccess: () => {
          setCurrentPassword('');
          setNewPassword('');
        },
      },
    );
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('account.password')}
        description={t('account.password.description')}
        footer={
          <>
            {changePassword.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('account.password.changed')}
              </span>
            )}
            <Button type="submit" disabled={!ready || changePassword.isPending}>
              {t('account.password.submit')}
            </Button>
          </>
        }
      >
        <div className="grid max-w-sm gap-4">
          <div className="flex flex-col gap-2">
            <Label htmlFor="current-password">{t('account.password.current')}</Label>
            <Input
              id="current-password"
              type="password"
              autoComplete="current-password"
              value={currentPassword}
              required
              onChange={(e) => setCurrentPassword(e.target.value)}
            />
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="new-password">{t('account.password.new')}</Label>
            <Input
              id="new-password"
              type="password"
              autoComplete="new-password"
              value={newPassword}
              required
              aria-invalid={pwError ? true : undefined}
              onChange={(e) => setNewPassword(e.target.value)}
            />
            {pwError && <p className="error m-0 text-sm">{pwError}</p>}
          </div>
        </div>
        {changePassword.error && <p className="error m-0">{changePassword.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
