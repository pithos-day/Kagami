import { NavLink } from 'react-router';
import { t } from '../../i18n/index.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

const tab =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';

/** 録画一覧とゴミ箱の切り替え。ゴミ箱は管理者だけが使うので、一般ユーザーには出さない */
export const RecordedTabs = () => {
  if (!useIsAdmin()) return null;
  return (
    <nav className="mb-4 inline-flex gap-1 rounded-lg bg-muted p-1" aria-label={t('recorded.tabs')}>
      <NavLink to="/recorded" end className={({ isActive }) => `${tab} ${isActive ? active : ''}`}>
        {t('recorded.tabs.list')}
      </NavLink>
      <NavLink
        to="/recorded/trash"
        className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
      >
        {t('trash.title')}
      </NavLink>
    </nav>
  );
};
