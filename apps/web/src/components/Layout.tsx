import { NavLink, Outlet } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';
import { AuthGate } from '../features/auth/AuthGate.tsx';
import { useCurrentUser } from '../features/auth/currentUser.ts';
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

  return (
    <div className="app">
      <header className="app-header">
        <span className="app-title">Kagami</span>
        <nav className="app-nav">
          <NavLink to="/" end>
            ホーム
          </NavLink>
          <NavLink to="/guide">番組表</NavLink>
          <NavLink to="/live">ライブ</NavLink>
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
