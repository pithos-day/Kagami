import { cn } from 'cn';
import { useState } from 'react';
import { channelLogoUrl } from '../../api/epgstation/urls.ts';

/**
 * 放送局のロゴ（EPGStation が Mirakurun から取ったもの）。ないときは局名の頭文字を出す。
 * ロゴは 16:9 なので、箱も 16:9 にして高さだけで大きさを決める（className には h-* を渡す）。
 * 背景を敷くと角丸の縁から透けて白い線に見えるので、ロゴの後ろには何も敷かない
 */
export const ChannelLogo = ({
  channelId,
  name,
  hasLogo = true,
  className,
}: {
  channelId: number;
  name: string;
  /** EPGStation の hasLogoData。false ならロゴを取りに行かない */
  hasLogo?: boolean;
  className?: string;
}) => {
  const [failed, setFailed] = useState(!hasLogo);
  const classes = cn(
    'flex aspect-video h-9 shrink-0 items-center justify-center overflow-hidden rounded-md',
    className,
  );
  if (failed) {
    return (
      <span
        className={cn(
          classes,
          'bg-muted px-1 text-center text-[0.65rem] font-bold leading-tight text-muted-foreground',
        )}
      >
        {name.slice(0, 3)}
      </span>
    );
  }
  return (
    <span className={classes}>
      <img
        src={channelLogoUrl(channelId)}
        alt=""
        className="h-full w-full object-cover"
        loading="lazy"
        onError={() => setFailed(true)}
      />
    </span>
  );
};
