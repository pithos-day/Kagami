import type { ReactNode } from 'react';
import { useIsAdmin } from './currentUser.ts';

/** 管理者だけが開ける画面。一般ユーザーには案内だけを出す（server でも断る） */
export const AdminOnly = ({ children }: { children: ReactNode }) =>
  useIsAdmin() ? children : <p className="page muted">この画面は管理者だけが使えます。</p>;
