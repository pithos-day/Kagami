import { type FormEvent, type ReactNode, useState } from 'react';
import { useAuthStatus, useLogin, useSetup } from '../../api/kagami/auth.ts';
import { CurrentUserContext } from './currentUser.ts';

/** ログインしていなければログイン画面（ユーザーがまだいなければ初期設定）を出す */
export const AuthGate = ({ children }: { children: ReactNode }) => {
  const status = useAuthStatus();

  if (status.error) return <p className="page error">{status.error.message}</p>;
  if (status.isPending) return <p className="page muted">読み込み中…</p>;
  if (!status.data.user) return <LoginForm setup={status.data.setupRequired} />;
  return (
    <CurrentUserContext.Provider value={status.data.user}>{children}</CurrentUserContext.Provider>
  );
};

const LoginForm = ({ setup }: { setup: boolean }) => {
  const login = useLogin();
  const createAdmin = useSetup();
  const mutation = setup ? createAdmin : login;
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    mutation.mutate({ name: name.trim(), password });
  };

  return (
    <form className="page login" onSubmit={submit}>
      <h1>Kagami</h1>
      {setup && (
        <p>
          最初の管理者を作ります。ほかの人のアカウントは、あとで管理者が「ユーザー」画面から追加します。
        </p>
      )}
      <label className="field-label">
        ユーザー名
        <input
          autoComplete="username"
          value={name}
          required
          onChange={(e) => setName(e.target.value)}
        />
      </label>
      <label className="field-label">
        パスワード{setup && '（8 文字以上）'}
        <input
          type="password"
          autoComplete={setup ? 'new-password' : 'current-password'}
          value={password}
          required
          minLength={setup ? 8 : undefined}
          onChange={(e) => setPassword(e.target.value)}
        />
      </label>
      {mutation.error && <p className="error">{mutation.error.message}</p>}
      <button type="submit" className="primary" disabled={mutation.isPending}>
        {setup ? '管理者を作ってログイン' : 'ログイン'}
      </button>
    </form>
  );
};
