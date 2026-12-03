import { NavLink, Outlet, useLocation } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';
import { AuthGate } from '../features/auth/AuthGate.tsx';
import { useCurrentUser } from '../features/auth/currentUser.ts';
import { AppIcon } from './AppIcon.tsx';
import { UserAvatar } from './UserAvatar.tsx';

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
            ホーム
          </NavLink>
          <NavLink to="/guide">番組表</NavLink>
          <NavLink to="/reserves">予約</NavLink>
          {isAdmin && <NavLink to="/rules">ルール</NavLink>}
          <NavLink to="/recorded">録画</NavLink>
          {isAdmin && <NavLink to="/users">ユーザー</NavLink>}
        </nav>
        <NavLink to="/account" className="app-account flex items-center gap-2">
          <span className="max-w-40 truncate">{user.displayName}</span>
          <UserAvatar person={user} size={28} />
        </NavLink>
      </header>
      <main className="app-main">
        <Outlet />
      </main>
    </div>
  );
};
