import { cn } from 'cn';
import type { ComponentProps } from 'react';

/** 注意書き（黄色の枠）。エラーではないが、知らせておくことに使う */
export const WarningNotice = ({ className, ...props }: ComponentProps<'p'>) => (
  <p
    className={cn(
      'rounded-md border border-amber-500/50 bg-amber-500/10 px-3 py-2 text-sm',
      className,
    )}
    {...props}
  />
);
