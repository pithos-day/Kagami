import { cn } from 'cn';
import { useState } from 'react';

/** 放送局のロゴ（EPGStation が Mirakurun から取ったもの）。ないときは局名の頭文字を出す */
export const ChannelLogo = ({
  channelId,
  name,
  className,
}: {
  channelId: number;
  name: string;
  className?: string;
}) => {
  const [failed, setFailed] = useState(false);
  const classes = cn(
    'flex h-9 w-16 shrink-0 items-center justify-center overflow-hidden rounded-md bg-white',
    className,
  );
  if (failed) {
    return (
      <span className={cn(classes, 'bg-muted text-xs font-bold text-muted-foreground')}>
        {name.slice(0, 3)}
      </span>
    );
  }
  return (
    <span className={classes}>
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
