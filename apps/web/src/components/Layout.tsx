import { NavLink, Outlet } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';

export const Layout = () => {
  useEpgEvents();

  return (
    <div className="app">
      <header className="app-header">
        <span className="app-title">Kagami</span>
        <nav className="app-nav">
          <NavLink to="/" end>
            番組表
          </NavLink>
          <NavLink to="/live">ライブ</NavLink>
          <NavLink to="/search">検索</NavLink>
          <NavLink to="/reserves">予約</NavLink>
          <NavLink to="/rules">ルール</NavLink>
          <NavLink to="/recorded">録画</NavLink>
        </nav>
      </header>
      <main className="app-main">
        <Outlet />
      </main>
    </div>
  );
};
