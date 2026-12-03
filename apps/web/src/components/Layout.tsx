import { NavLink, Outlet } from 'react-router';

export const Layout = () => (
  <div className="app">
    <header className="app-header">
      <span className="app-title">Kagami</span>
      <nav className="app-nav">
        <NavLink to="/" end>
          番組表
        </NavLink>
        <NavLink to="/reserves">予約</NavLink>
      </nav>
    </header>
    <main className="app-main">
      <Outlet />
    </main>
  </div>
);
