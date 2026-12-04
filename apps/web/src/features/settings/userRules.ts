import type { User } from '../../api/kagami/auth.ts';

// server（apps/server/internal/store/store.go）と同じ決まり。先に画面で断るためのもので、server でも検証する

const NAME_MAX = 32;
const PASSWORD_MIN_BYTES = 8;

/** 権限を一般に下げる・削除すると管理者がいなくなるユーザーか */
export const isLastAdmin = (users: readonly User[], id: string) => {
  const admins = users.filter((u) => u.role === 'admin');
  return admins.length === 1 && admins[0]?.id === id;
};

/** パスワードの長さの問題。server は UTF-8 のバイト数で数えるので合わせる */
export const passwordError = (password: string): string | undefined =>
  new TextEncoder().encode(password).length < PASSWORD_MIN_BYTES
    ? 'パスワードは 8 文字以上にしてください'
    : undefined;

/** ログイン名の問題。大文字と小文字は区別せずに重なりを見る */
export const userNameError = (name: string, users: readonly User[]): string | undefined => {
  const length = [...name].length;
  if (length < 1 || length > NAME_MAX || name.trim() !== name || /[/\t\n\r]/.test(name))
    return '名前は 1〜32 文字で、前後の空白や記号の / は使えません';
  const lower = name.toLowerCase();
  if (users.some((u) => u.name.toLowerCase() === lower)) return 'その名前はすでに使われています';
  return undefined;
};
