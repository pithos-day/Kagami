import {
  Clapperboard,
  History,
  LogOut,
  Palette,
  RadioTower,
  Settings,
  Star,
  UserRound,
} from 'lucide-react';
import { Link } from 'react-router';
import { useLogout } from '../api/kagami/auth.ts';
import { roleLabel, useCurrentUser } from '../features/auth/currentUser.ts';
import { ADMIN_SETTINGS_HOME } from '../features/settings/SettingsLayout.tsx';
import { t } from '../i18n/index.ts';
import { UserAvatar } from './UserAvatar.tsx';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './ui/dropdown-menu.tsx';

// 項目は既定より 1.15 倍くらい大きくする（押しやすく、読みやすく）
const item = "gap-2.5 px-2 py-2 text-[0.95rem] [&_svg:not([class*='size-'])]:size-[1.15rem]";
// リンクの項目。ブラウザの既定のリンクの色と下線を消す
const linkItem = `${item} text-inherit no-underline`;

/** 右上のアイコン。押すと GitHub のようにメニューが下に開く */
export const UserMenu = () => {
  const user = useCurrentUser();
  const logout = useLogout();

  return (
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger
        aria-label={t('userMenu.open')}
        className="ml-auto shrink-0 rounded-full border-0 bg-transparent p-0 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <UserAvatar person={user} size={32} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68 p-1.5">
        <DropdownMenuLabel className="flex items-center gap-2.5 px-2 py-2 text-[0.95rem] text-foreground">
          <UserAvatar person={user} size={38} />
          <span className="min-w-0">
            <span className="block truncate font-semibold">{user.displayName}</span>
            <span className="block truncate text-sm font-normal text-muted-foreground">
              {user.name}・{roleLabel(user.role)}
            </span>
          </span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/recorded/mine" className={linkItem}>
            <Clapperboard />
            {t('userMenu.mine')}
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link to="/recorded/favorites" className={linkItem}>
            <Star />
            {t('userMenu.favorites')}
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link to="/history" className={linkItem}>
            <History />
            {t('userMenu.history')}
          </Link>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/settings/account" className={linkItem}>
            <UserRound />
            {t('userMenu.account')}
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <Link to="/settings/appearance" className={linkItem}>
            <Palette />
            {t('userMenu.appearance')}
          </Link>
        </DropdownMenuItem>
        {user.role === 'admin' && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link to={ADMIN_SETTINGS_HOME} className={linkItem}>
                <Settings />
                {t('userMenu.appSettings')}
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <Link to="/settings/antenna" className={linkItem}>
                <RadioTower />
                {t('userMenu.antenna')}
              </Link>
            </DropdownMenuItem>
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem
          className={item}
          disabled={logout.isPending}
          onSelect={() => logout.mutate()}
        >
          <LogOut />
          {t('userMenu.logout')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
};
