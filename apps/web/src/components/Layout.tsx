import { useRef } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';
import { AuthGate } from '../features/auth/AuthGate.tsx';
import { useCurrentUser } from '../features/auth/currentUser.ts';
import { t } from '../i18n/index.ts';
import { useBranding } from '../lib/branding.ts';
import { useHideOnScroll } from '../lib/useHideOnScroll.ts';
import { AppFooter } from './AppFooter.tsx';
import { BrandIcon } from './BrandIcon.tsx';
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
  const { pathname } = useLocation();
  const watching = pathname.startsWith('/live/');
  const branding = useBranding();
  const mainRef = useRef<HTMLElement>(null);
  // 番組表は画面の高さいっぱいに使い、中でスクロールするのでフッターを付けない
  const footer = pathname !== '/guide';
  // スマホでは下にスクロールしたらヘッダーを隠し、上に戻したら出す。
  // 番組表は中身の高さが画面に合わせて決まっていて、隠すと上に空きができるので隠さない。
  // 視聴画面はヘッダーを中身と一緒に流し、プレイヤーだけを固定する（CSS で切り替える）
  const headerHidden = useHideOnScroll(mainRef) && footer && !watching;

  return (
    <div className="app" data-watching={watching || undefined}>
      <header className="app-header" data-hidden={headerHidden || undefined}>
        <span className="app-title flex min-w-0 shrink-0 items-center gap-2">
          <BrandIcon className="size-6 shrink-0" />
          {/* 設定で長い名前にしても、ナビゲーションを押し出さない */}
          <span className="max-w-[40vw] truncate">{branding.name}</span>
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
      <main className="app-main" ref={mainRef}>
        <div className="app-content">
          <Outlet />
        </div>
        {footer && <AppFooter />}
      </main>
    </div>
  );
};
