import { NavLink } from 'react-router';
import { t } from '../../i18n/index.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

const tab =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';

/** 予約一覧とルールの切り替え。ルールは管理者だけが使うので、一般ユーザーには出さない */
export const ReservesTabs = () => {
  if (!useIsAdmin()) return null;
  return (
    <nav className="mb-4 inline-flex gap-1 rounded-lg bg-muted p-1" aria-label={t('reserves.tabs')}>
      <NavLink to="/reserves" end className={({ isActive }) => `${tab} ${isActive ? active : ''}`}>
        {t('reserves.tabs.list')}
      </NavLink>
      <NavLink
        to="/reserves/rules"
        className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
      >
        {t('reserves.rule')}
      </NavLink>
    </nav>
  );
};
