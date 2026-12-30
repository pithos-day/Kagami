import type { ReactNode } from 'react';
import { t } from '../../i18n/index.ts';
import { useIsAdmin } from './currentUser.ts';

/** 管理者だけが開ける画面。一般ユーザーには案内だけを出す（server でも断る） */
export const AdminOnly = ({ children }: { children: ReactNode }) =>
  useIsAdmin() ? children : <p className="page muted">{t('adminOnly.page')}</p>;
