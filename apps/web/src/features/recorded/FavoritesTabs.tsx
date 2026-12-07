import { NavLink } from 'react-router';
import { t } from '../../i18n/index.ts';

const tab =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';

/** お気に入りの録画とクリップの切り替え */
export const FavoritesTabs = () => (
  <nav className="mb-4 inline-flex gap-1 rounded-lg bg-muted p-1" aria-label={t('favorites.tabs')}>
    <NavLink
      to="/recorded/favorites"
      end
      className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
    >
      {t('favorites.tabs.recorded')}
    </NavLink>
    <NavLink
      to="/recorded/favorites/clips"
      className={({ isActive }) => `${tab} ${isActive ? active : ''}`}
    >
      {t('favorites.tabs.clips')}
    </NavLink>
  </nav>
);
