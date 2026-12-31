import { useEffect, useRef } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router';
import { useEpgEvents } from '../api/epgstation/useEpgEvents.ts';
import { syncPush } from '../api/kagami/push.ts';
import { AuthGate } from '../features/auth/AuthGate.tsx';
import { useCurrentUser } from '../features/auth/currentUser.ts';
import { TvRemoteBar } from '../features/tv/TvRemoteBar.tsx';
import { t } from '../i18n/index.ts';
import { useBranding } from '../lib/branding.ts';
import { startPreferenceSync, usePreferenceSyncError } from '../lib/preferenceSync.ts';
import { useHideOnScroll } from '../lib/useHideOnScroll.ts';
import { useScrollRestoration } from '../lib/useScrollRestoration.ts';
import { AppFooter } from './AppFooter.tsx';
import { BrandIcon } from './BrandIcon.tsx';
import { LoadFailureNotice } from './LoadFailureNotice.tsx';
import { UserMenu } from './UserMenu.tsx';

export const Layout = () => (
  <AuthGate>
    <AppShell />
  </AuthGate>
);

const AppShell = () => {
  useEpgEvents();
  // 表示の設定をアカウントと同期する（ログインしている間だけ）
  useEffect(() => startPreferenceSync(), []);
  // この端末で通知を受け取る設定なら、登録が残っているか確かめる。直せなければ、通知の設定のページで分かる
  const user = useCurrentUser();
  useEffect(() => {
    syncPush(user.id).catch(() => {});
  }, [user.id]);
  const [syncError, clearSyncError] = usePreferenceSyncError();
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
  // 戻る・進むで一覧に戻ったとき、見ていた位置から続けられるようにする
  useScrollRestoration(mainRef);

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
          <NavLink to="/recorded">{t('nav.recorded')}</NavLink>
        </nav>
        <UserMenu />
      </header>
      <main className="app-main" ref={mainRef}>
        <div className="app-content">
          {syncError && (
            <div
              role="alert"
              className="mx-auto mt-2 flex max-w-5xl items-center gap-3 rounded-md border border-amber-500/50 bg-amber-500/10 px-3 py-2 text-sm max-md:mx-4"
            >
              <span className="flex-1 whitespace-pre-line">
                {t('preferences.syncError', { error: syncError })}
              </span>
              <button
                type="button"
                className="text-muted-foreground underline"
                onClick={clearSyncError}
              >
                {t('preferences.syncError.close')}
              </button>
            </div>
          )}
          <Outlet />
        </div>
        {footer && <AppFooter />}
      </main>
      <TvRemoteBar />
      <LoadFailureNotice />
    </div>
  );
};
