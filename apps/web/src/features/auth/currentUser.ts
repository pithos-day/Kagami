import { createContext, useContext } from 'react';
import type { User } from '../../api/kagami/auth.ts';

export const CurrentUserContext = createContext<User | undefined>(undefined);

/** ログイン中のユーザー。AuthGate の内側でだけ使う */
export const useCurrentUser = (): User => {
  const user = useContext(CurrentUserContext);
  if (!user) throw new Error('ログインしていません');
  return user;
};

export const useIsAdmin = () => useCurrentUser().role === 'admin';
