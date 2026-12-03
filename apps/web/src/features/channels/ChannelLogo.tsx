import { cn } from 'cn';
import { useState } from 'react';

/** 放送局のロゴ（EPGStation が Mirakurun から取ったもの）。ないときは局名の頭文字を出す */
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
    'flex h-9 w-16 shrink-0 items-center justify-center overflow-hidden rounded-md',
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
    <span className={cn(classes, 'bg-white')}>
      <img
        src={`/api/epg/channels/${channelId}/logo`}
        alt=""
        className="h-full w-full object-contain"
        loading="lazy"
        onError={() => setFailed(true)}
      />
    </span>
  );
};
