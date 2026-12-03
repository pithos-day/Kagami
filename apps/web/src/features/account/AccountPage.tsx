import { type ChangeEvent, type FormEvent, useState } from 'react';
import {
  useChangePassword,
  useDeleteAvatar,
  useLogout,
  useUpdateProfile,
  useUploadAvatar,
} from '../../api/kagami/auth.ts';
import { UserAvatar } from '../../components/UserAvatar.tsx';
import { squareImage } from '../../lib/squareImage.ts';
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
        <h1>{user.displayName}</h1>
        <button type="button" disabled={logout.isPending} onClick={() => logout.mutate()}>
          ログアウト
        </button>
      </div>
      <p className="muted">
        ログイン名 {user.name}・{user.role === 'admin' ? '管理者' : '一般ユーザー'}
      </p>

      <ProfileForm />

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

const ProfileForm = () => {
  const user = useCurrentUser();
  const updateProfile = useUpdateProfile();
  const uploadAvatar = useUploadAvatar();
  const deleteAvatar = useDeleteAvatar();
  const [displayName, setDisplayName] = useState(user.displayName);
  const [imageError, setImageError] = useState<string>();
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
    updateProfile.mutate({ displayName });
  };

  return (
    <form className="login" onSubmit={submit}>
      <h2>プロフィール</h2>
      <div className="flex items-center gap-4">
        <UserAvatar person={user} size={80} />
        <div className="flex flex-wrap gap-2">
          <label className="button">
            画像を選ぶ
            <input type="file" accept="image/*" className="sr-only" onChange={pickImage} />
          </label>
          {user.avatarVersion > 0 && (
            <button
              type="button"
              disabled={deleteAvatar.isPending}
              onClick={() => deleteAvatar.mutate()}
            >
              初期アイコンに戻す
            </button>
          )}
        </div>
      </div>
      <label className="field-label">
        表示名（空にするとログイン名を表示）
        <input
          value={displayName}
          maxLength={32}
          onChange={(e) => setDisplayName(e.target.value)}
        />
      </label>
      {error && <p className="error">{error}</p>}
      {updateProfile.isSuccess && <p>保存しました。</p>}
      <button type="submit" className="primary" disabled={updateProfile.isPending}>
        保存する
      </button>
    </form>
  );
};
