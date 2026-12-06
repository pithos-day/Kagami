import { type FormEvent, useState } from 'react';
import type { Role, User } from '../../api/kagami/auth.ts';
import { useCreateUser, useDeleteUser, useUpdateUser, useUsers } from '../../api/kagami/users.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { UserAvatar } from '../../components/UserAvatar.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import { useCurrentUser } from '../auth/currentUser.ts';
import { isLastAdmin, passwordError, userNameError } from './userRules.ts';

/** ユーザーの一覧と、権限の変更・パスワードの再設定・削除 */
export const UsersSettings = () => {
  const users = useUsers();
  const updateUser = useUpdateUser();
  const deleteUser = useDeleteUser();
  const error = users.error ?? updateUser.error ?? deleteUser.error;
  const pending = updateUser.isPending || deleteUser.isPending;
  // 削除を確かめているユーザー
  const [deleting, setDeleting] = useState<User>();

  return (
    <SettingsPanel
      title={
        users.data
          ? t('appSettings.users.count', { count: users.data.length })
          : t('appSettings.users')
      }
      description={t('appSettings.users.description')}
    >
      {users.isPending && <p className="muted m-0">{t('common.loading')}</p>}
      {error && <p className="error m-0">{error.message}</p>}
      {deleting && (
        <ConfirmDialog
          title={t('appSettings.users.delete.title', { name: deleting.displayName })}
          confirmLabel={t('common.delete')}
          danger
          onConfirm={() => {
            deleteUser.mutate(deleting.id);
            setDeleting(undefined);
          }}
          onCancel={() => setDeleting(undefined)}
        >
          <p className="program-dialog-meta">{t('appSettings.users.delete.description')}</p>
        </ConfirmDialog>
      )}
      {users.data && (
        <ul className="list">
          {users.data.map((user) => (
            <UserRow
              key={user.id}
              user={user}
              lastAdmin={isLastAdmin(users.data, user.id)}
              pending={pending}
              onRole={(role) => updateUser.mutate({ id: user.id, role })}
              onPassword={(password) => updateUser.mutate({ id: user.id, password })}
              onDelete={() => setDeleting(user)}
            />
          ))}
        </ul>
      )}
    </SettingsPanel>
  );
};

type RowProps = {
  user: User;
  /** 最後の管理者は一般に下げたり消したりできない（管理者がいなくなる） */
  lastAdmin: boolean;
  pending: boolean;
  onRole: (role: Role) => void;
  onPassword: (password: string) => void;
  onDelete: () => void;
};

const UserRow = ({ user, lastAdmin, pending, onRole, onPassword, onDelete }: RowProps) => {
  const me = useCurrentUser();
  const [resetting, setResetting] = useState(false);
  return (
    <li className="list-row flex-wrap">
      <div>
        <p className="list-title m-0 flex items-center gap-2">
          <UserAvatar person={user} size={24} />
          {user.displayName}
          {user.id === me.id && <span className="badge">{t('appSettings.users.me')}</span>}
        </p>
        <p className="list-meta m-0">
          {t('appSettings.users.loginName', { name: user.name })}・
          {t(user.role === 'admin' ? 'role.admin' : 'role.user')}
        </p>
        {lastAdmin && <p className="list-meta m-0">{t('appSettings.users.lastAdmin')}</p>}
      </div>
      <div className="inline-fields">
        <select
          value={user.role}
          disabled={pending || lastAdmin}
          aria-label={t('appSettings.users.role')}
          onChange={(e) => onRole(e.target.value as Role)}
        >
          <option value="user">{t('role.user')}</option>
          <option value="admin">{t('role.admin')}</option>
        </select>
        <button type="button" disabled={pending} onClick={() => setResetting(true)}>
          {t('appSettings.users.resetPassword')}
        </button>
        {resetting && (
          <PasswordDialog
            user={user}
            onConfirm={(password) => {
              onPassword(password);
              setResetting(false);
            }}
            onCancel={() => setResetting(false)}
          />
        )}
        <button type="button" className="danger" disabled={pending || lastAdmin} onClick={onDelete}>
          {t('common.delete')}
        </button>
      </div>
    </li>
  );
};

/** パスワードの再設定。短すぎるパスワードは確定できなくする */
const PasswordDialog = ({
  user,
  onConfirm,
  onCancel,
}: {
  user: User;
  onConfirm: (password: string) => void;
  onCancel: () => void;
}) => {
  const [password, setPassword] = useState('');
  const error = password === '' ? undefined : passwordError(password);
  return (
    <ConfirmDialog
      title={t('appSettings.users.resetPassword.title', { name: user.displayName })}
      confirmLabel={t('appSettings.users.resetPassword.submit')}
      confirmDisabled={password === '' || error !== undefined}
      onConfirm={() => onConfirm(password)}
      onCancel={onCancel}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor="reset-password">{t('appSettings.users.resetPassword.password')}</Label>
        <Input
          id="reset-password"
          type="password"
          autoComplete="new-password"
          data-autofocus
          value={password}
          aria-invalid={error ? true : undefined}
          onChange={(e) => setPassword(e.target.value)}
        />
        {error && <p className="error m-0 text-sm">{error}</p>}
      </div>
    </ConfirmDialog>
  );
};

/** ユーザーを追加する */
export const NewUserSettings = () => {
  const users = useUsers();
  const createUser = useCreateUser();
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<Role>('user');

  const trimmed = name.trim();
  // 一覧がまだ取れていないときは重なりを見ずに server に任せる
  const nameError = trimmed === '' ? undefined : userNameError(trimmed, users.data ?? []);
  const pwError = password === '' ? undefined : passwordError(password);
  const ready = trimmed !== '' && password !== '' && !nameError && !pwError;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    createUser.mutate(
      { name: trimmed, password, role },
      {
        onSuccess: () => {
          setName('');
          setPassword('');
          setRole('user');
        },
      },
    );
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('appSettings.newUser')}
        description={t('appSettings.newUser.description')}
        footer={
          <Button type="submit" disabled={!ready || createUser.isPending}>
            {t('appSettings.newUser.submit')}
          </Button>
        }
      >
        <div className="grid max-w-sm gap-4">
          <div className="flex flex-col gap-2">
            <Label htmlFor="new-user-name">{t('appSettings.newUser.name')}</Label>
            <Input
              id="new-user-name"
              value={name}
              required
              aria-invalid={nameError ? true : undefined}
              onChange={(e) => setName(e.target.value)}
            />
            {nameError && <p className="error m-0 text-sm">{nameError}</p>}
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="new-user-password">{t('appSettings.newUser.password')}</Label>
            <Input
              id="new-user-password"
              type="password"
              autoComplete="new-password"
              value={password}
              required
              aria-invalid={pwError ? true : undefined}
              onChange={(e) => setPassword(e.target.value)}
            />
            <p className="m-0 text-xs text-muted-foreground">
              {t('appSettings.newUser.password.hint')}
            </p>
            {pwError && <p className="error m-0 text-sm">{pwError}</p>}
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="new-user-role">{t('appSettings.newUser.role')}</Label>
            <select
              id="new-user-role"
              value={role}
              onChange={(e) => setRole(e.target.value as Role)}
            >
              <option value="user">{t('appSettings.newUser.role.user')}</option>
              <option value="admin">{t('appSettings.newUser.role.admin')}</option>
            </select>
          </div>
        </div>
        {createUser.error && <p className="error m-0">{createUser.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
