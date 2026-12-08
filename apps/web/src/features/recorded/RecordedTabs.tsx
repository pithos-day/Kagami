import { NavLink } from 'react-router';
import { t } from '../../i18n/index.ts';
import { useCanSeeCmLibrary } from '../clips/cmLibraryAccess.ts';

const tab =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';

/**
 * 録画一覧・クリップ・集めた CM・ゴミ箱の切り替え。ゴミ箱は全員に出す
 * （一般ユーザーは自分のクリップだけ、録画は管理者だけが見られる）。
 * 集めた CM は、試験的な機能を有効にしているときに管理者だけに出す
 */
export const RecordedTabs = () => {
  const canSeeCm = useCanSeeCmLibrary();
  return (
    <nav className="mb-4 inline-flex gap-1 rounded-lg bg-muted p-1" aria-label={t('recorded.tabs')}>
      <NavLink to="/recorded" end className={({ isActive }) => `${tab} ${isActive ? active : ''}`}>
        {t('recorded.tabs.list')}
      </NavLink>
      <NavLink
        to="/recorded/clips"
        className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
      >
        {t('recorded.tabs.clips')}
      </NavLink>
      {canSeeCm && (
        <NavLink to="/recorded/cm" className={({ isActive }) => `${tab} ${isActive ? active : ''}`}>
          {t('recorded.tabs.cm')}
        </NavLink>
      )}
      <NavLink
        to="/recorded/trash"
        className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
      >
        {t('trash.title')}
      </NavLink>
    </nav>
  );
};
