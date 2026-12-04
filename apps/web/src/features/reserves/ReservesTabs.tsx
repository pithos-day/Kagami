import { NavLink } from 'react-router';
import { useIsAdmin } from '../auth/currentUser.ts';

const tab =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';

/** 予約一覧とルールの切り替え。ルールは管理者だけが使うので、一般ユーザーには出さない */
export const ReservesTabs = () => {
  if (!useIsAdmin()) return null;
  return (
    <nav className="mb-4 inline-flex gap-1 rounded-lg bg-muted p-1" aria-label="予約の表示">
      <NavLink to="/reserves" end className={({ isActive }) => `${tab} ${isActive ? active : ''}`}>
        予約一覧
      </NavLink>
      <NavLink
        to="/reserves/rules"
        className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
      >
        ルール
      </NavLink>
    </nav>
  );
};
