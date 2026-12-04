import { LogOut, Palette, UserRound } from 'lucide-react';
import { Link } from 'react-router';
import { useLogout } from '../api/kagami/auth.ts';
import { useCurrentUser } from '../features/auth/currentUser.ts';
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

// リンクの項目。ブラウザの既定のリンクの色と下線を消す
const linkItem = 'text-inherit no-underline';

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
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuLabel className="flex items-center gap-2 py-2 text-sm text-foreground">
          <UserAvatar person={user} size={32} />
          <span className="min-w-0">
            <span className="block truncate font-semibold">{user.displayName}</span>
            <span className="block truncate text-xs font-normal text-muted-foreground">
              {user.name}・{t(user.role === 'admin' ? 'role.admin' : 'role.user')}
            </span>
          </span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/account" className={linkItem}>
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
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={logout.isPending} onSelect={() => logout.mutate()}>
          <LogOut />
          {t('userMenu.logout')}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
};
