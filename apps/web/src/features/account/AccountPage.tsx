import { type FormEvent, useState } from 'react';
import { useChangePassword, useLogout } from '../../api/kagami/auth.ts';
import { useCurrentUser } from '../auth/currentUser.ts';

export const AccountPage = () => {
  const user = useCurrentUser();
  const logout = useLogout();
  const changePassword = useChangePassword();
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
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
    <section className="page account">
      <div className="page-header">
        <h1>{user.name}</h1>
        <button type="button" disabled={logout.isPending} onClick={() => logout.mutate()}>
          ログアウト
        </button>
      </div>
      <p className="muted">{user.role === 'admin' ? '管理者' : '一般ユーザー'}</p>

      <form className="login" onSubmit={submit}>
        <h2>パスワードの変更</h2>
        <label className="field-label">
          今のパスワード
          <input
            type="password"
            autoComplete="current-password"
            value={currentPassword}
            required
            onChange={(e) => setCurrentPassword(e.target.value)}
          />
        </label>
        <label className="field-label">
          新しいパスワード（8 文字以上）
          <input
            type="password"
            autoComplete="new-password"
            value={newPassword}
            required
            minLength={8}
            onChange={(e) => setNewPassword(e.target.value)}
          />
        </label>
        <p className="muted">変更すると、ほかの端末ではログインし直しになります。</p>
        {changePassword.error && <p className="error">{changePassword.error.message}</p>}
        {changePassword.isSuccess && <p>変更しました。</p>}
        <button type="submit" className="primary" disabled={changePassword.isPending}>
          変更する
        </button>
      </form>
    </section>
  );
};
