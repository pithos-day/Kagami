import { type FormEvent, useState } from 'react';
import {
  type Role,
  type User,
  useCreateUser,
  useDeleteUser,
  useUpdateUser,
  useUsers,
} from '../../api/kagami/auth.ts';
import { UserAvatar } from '../../components/UserAvatar.tsx';
import { useCurrentUser } from '../auth/currentUser.ts';

const ROLE_LABEL: Record<Role, string> = { admin: '管理者', user: '一般' };

/** 管理者がユーザーを追加・変更・削除する */
export const UsersPage = () => {
  const users = useUsers();
  const updateUser = useUpdateUser();
  const deleteUser = useDeleteUser();
  const error = updateUser.error ?? deleteUser.error;

  if (users.error) return <p className="page error">{users.error.message}</p>;
  if (users.isPending) return <p className="page muted">読み込み中…</p>;

  return (
    <section className="page">
      <div className="page-header">
        <h1>ユーザー {users.data.length} 人</h1>
      </div>
      {error && <p className="error">{error.message}</p>}
      <ul className="list">
        {users.data.map((user) => (
          <UserRow
            key={user.id}
            user={user}
            pending={updateUser.isPending || deleteUser.isPending}
            onRole={(role) => updateUser.mutate({ id: user.id, role })}
            onPassword={(password) => updateUser.mutate({ id: user.id, password })}
            onDelete={() => {
              if (window.confirm(`「${user.displayName}」を削除しますか？`))
                deleteUser.mutate(user.id);
            }}
          />
        ))}
      </ul>
      <NewUserForm />
    </section>
  );
};

type RowProps = {
  user: User;
  pending: boolean;
  onRole: (role: Role) => void;
  onPassword: (password: string) => void;
  onDelete: () => void;
};

const UserRow = ({ user, pending, onRole, onPassword, onDelete }: RowProps) => {
  const me = useCurrentUser();
  return (
    <li className="list-item">
      <div>
        <p className="list-title flex items-center gap-2">
          <UserAvatar person={user} size={24} />
          {user.displayName}
          {user.id === me.id && <span className="badge">自分</span>}
        </p>
        <p className="list-meta">
          ログイン名 {user.name}・{ROLE_LABEL[user.role]}
        </p>
      </div>
      <div className="inline-fields">
        <select
          value={user.role}
          disabled={pending}
          aria-label="権限"
          onChange={(e) => onRole(e.target.value as Role)}
        >
          <option value="user">一般</option>
          <option value="admin">管理者</option>
        </select>
        <button
          type="button"
          disabled={pending}
          onClick={() => {
            const password = window.prompt(`「${user.name}」の新しいパスワード（8 文字以上）`);
            if (password) onPassword(password);
          }}
        >
          パスワードを再設定
        </button>
        <button type="button" className="danger" disabled={pending} onClick={onDelete}>
          削除
        </button>
      </div>
    </li>
  );
};

const NewUserForm = () => {
  const createUser = useCreateUser();
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState<Role>('user');

  const submit = (e: FormEvent) => {
    e.preventDefault();
    createUser.mutate(
      { name: name.trim(), password, role },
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
    <form className="login" onSubmit={submit}>
      <h2>ユーザーを追加</h2>
      <label className="field-label">
        ユーザー名
        <input value={name} required onChange={(e) => setName(e.target.value)} />
      </label>
      <label className="field-label">
        最初のパスワード（8 文字以上。本人に伝え、ログイン後に変えてもらう）
        <input
          type="password"
          autoComplete="new-password"
          value={password}
          required
          minLength={8}
          onChange={(e) => setPassword(e.target.value)}
        />
      </label>
      <label className="inline-fields">
        権限
        <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
          <option value="user">一般（予約と視聴）</option>
          <option value="admin">管理者（削除・ルール・ユーザー管理も）</option>
        </select>
      </label>
      {createUser.error && <p className="error">{createUser.error.message}</p>}
      <button type="submit" className="primary" disabled={createUser.isPending}>
        追加する
      </button>
    </form>
  );
};
