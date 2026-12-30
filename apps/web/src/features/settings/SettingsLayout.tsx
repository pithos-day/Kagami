import {
  Bell,
  Clapperboard,
  FlaskConical,
  HardDrive,
  History,
  Keyboard,
  ListVideo,
  type LucideIcon,
  Megaphone,
  Palette,
  RadioTower,
  Tv,
  UserRound,
  Users,
} from 'lucide-react';
import { Navigate, NavLink, Outlet } from 'react-router';
import { type MessageKey, t } from '../../i18n/index.ts';
import { hasExperimentalFeatures } from '../../lib/experimental.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

type Item = { to: string; label: MessageKey; icon: LucideIcon };
type Group = { label: MessageKey; items: Item[]; admin?: boolean };

const GROUPS: Group[] = [
  {
    label: 'settings.personal',
    items: [
      { to: '/settings/account', label: 'settings.account', icon: UserRound },
      { to: '/settings/appearance', label: 'settings.appearance', icon: Palette },
      { to: '/settings/channels', label: 'settings.channels', icon: ListVideo },
      { to: '/settings/notifications', label: 'settings.notifications', icon: Bell },
      { to: '/settings/keyboard', label: 'settings.keyboard', icon: Keyboard },
    ],
  },
  {
    label: 'settings.admin',
    admin: true,
    items: [
      { to: '/settings/storage', label: 'appSettings.storage', icon: HardDrive },
      { to: '/settings/history', label: 'appSettings.history', icon: History },
      { to: '/settings/on-air', label: 'appSettings.onAir', icon: Tv },
      { to: '/settings/encoding', label: 'appSettings.encoding', icon: Clapperboard },
      { to: '/settings/cm', label: 'appSettings.cm', icon: Megaphone },
      { to: '/settings/users', label: 'appSettings.users', icon: Users },
      { to: '/settings/antenna', label: 'settings.antenna', icon: RadioTower },
    ],
  },
  // 試験的な機能は、ユーザーごとの設定と管理者の設定を同じページにまとめる（管理者の設定はページの中で出し分ける）。
  // 試験的な機能が 1 つもないときは、押しても何も変わらないのでメニューに出さない
  ...(hasExperimentalFeatures()
    ? [
        {
          label: 'settings.experimental',
          items: [
            {
              to: '/settings/experimental',
              label: 'settings.experimental.general',
              icon: FlaskConical,
            },
          ],
        } satisfies Group,
      ]
    : []),
];

/** 管理の設定の先頭（ユーザーメニューの「アプリの設定」が開くページ） */
export const ADMIN_SETTINGS_HOME = '/settings/storage';

const item =
  'flex shrink-0 items-center gap-2 rounded-md px-3 py-1.5 text-sm whitespace-nowrap text-muted-foreground no-underline transition-colors hover:bg-muted hover:text-foreground [&_svg]:size-4';
const activeItem = 'bg-muted font-medium text-foreground';

/**
 * 設定のページの枠。左のメニューで項目を選び、右に 1 項目ずつ出す（GitHub の設定と同じ形）。
 * 狭い画面ではメニューを上に横並びにして、横にスクロールできるようにする。管理の項目は管理者にだけ出す
 */
export const SettingsLayout = () => {
  const isAdmin = useIsAdmin();
  const groups = GROUPS.filter((g) => !g.admin || isAdmin);
  return (
    <div className="page mx-auto grid w-full max-w-5xl gap-6 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-8">
      <nav
        aria-label={t('settings.nav')}
        className="flex gap-1 overflow-x-auto max-md:-mx-4 max-md:px-4 max-md:pb-1 md:flex-col md:gap-4"
      >
        {groups.map((group) => (
          <div key={group.label} className="flex gap-1 max-md:contents md:flex-col">
            <p className="m-0 px-3 pb-1 text-xs font-semibold text-muted-foreground max-md:hidden">
              {t(group.label)}
            </p>
            {group.items.map(({ to, label, icon: Icon }) => (
              <NavLink
                key={to}
                to={to}
                className={({ isActive }) => `${item} ${isActive ? activeItem : ''}`}
              >
                <Icon aria-hidden />
                {t(label)}
              </NavLink>
            ))}
          </div>
        ))}
      </nav>
      <div className="min-w-0">
        <Outlet />
      </div>
    </div>
  );
};

/** /settings を開いたときは、管理者なら管理の設定の先頭、そうでなければアカウントへ */
export const SettingsIndex = () => (
  <Navigate to={useIsAdmin() ? ADMIN_SETTINGS_HOME : '/settings/account'} replace />
);
