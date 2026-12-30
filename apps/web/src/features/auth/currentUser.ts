import { createContext, useContext } from 'react';
import type { Role, User } from '../../api/kagami/auth.ts';
import { t } from '../../i18n/index.ts';

export const CurrentUserContext = createContext<User | undefined>(undefined);

/** ログイン中のユーザー。AuthGate の内側でだけ使う */
export const useCurrentUser = (): User => {
  const user = useContext(CurrentUserContext);
  if (!user) throw new Error(t('error.notLoggedIn'));
  return user;
};

export const useIsAdmin = () => useCurrentUser().role === 'admin';

/** 権限の表示名 */
export const roleLabel = (role: Role) => t(role === 'admin' ? 'role.admin' : 'role.user');
