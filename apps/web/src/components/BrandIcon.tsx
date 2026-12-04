import { cn } from 'cn';
import { useBranding } from '../lib/branding.ts';
import { AppIcon } from './AppIcon.tsx';

/** アプリのアイコン。設定で差し替えていればその画像、なければ同梱のアイコン（テーマの色） */
export const BrandIcon = ({ className }: { className?: string }) => {
  const { iconUrl } = useBranding();
  return iconUrl ? (
    <img src={iconUrl} alt="" className={cn('object-contain', className)} />
  ) : (
    <AppIcon className={cn('text-primary', className)} />
  );
};
