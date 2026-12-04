import { NavLink, Outlet, useLocation } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';
import { AuthGate } from '../features/auth/AuthGate.tsx';
import { useCurrentUser } from '../features/auth/currentUser.ts';
import { t } from '../i18n/index.ts';
import { AppIcon } from './AppIcon.tsx';
import { UserMenu } from './UserMenu.tsx';

export const Layout = () => (
  <AuthGate>
    <AppShell />
  </AuthGate>
);

const AppShell = () => {
  useEpgEvents();
  const user = useCurrentUser();
  const isAdmin = user.role === 'admin';
  // 視聴画面はトップページから開くので、ホームを選ばれた状態にする
  const watching = useLocation().pathname.startsWith('/live/');

  return (
    <div className="app">
      <header className="app-header">
        <span className="app-title flex items-center gap-2">
          <AppIcon className="size-6 text-primary" />
          Kagami
        </span>
        <nav className="app-nav">
          <NavLink to="/" end className={({ isActive }) => (isActive || watching ? 'active' : '')}>
            {t('nav.home')}
          </NavLink>
          <NavLink to="/guide">{t('nav.guide')}</NavLink>
          <NavLink to="/reserves">{t('nav.reserves')}</NavLink>
          {isAdmin && <NavLink to="/rules">{t('nav.rules')}</NavLink>}
          <NavLink to="/recorded">{t('nav.recorded')}</NavLink>
          {isAdmin && <NavLink to="/users">{t('nav.users')}</NavLink>}
        </nav>
        <UserMenu />
      </header>
      <main className="app-main">
        <Outlet />
      </main>
    </div>
  );
};
