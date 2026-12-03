import { cn } from 'cn';
import { Link } from 'react-router';
import { useBroadcasting } from '../../api/epgstation/queries.ts';
import { formatTime } from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { ChannelLogo } from './ChannelLogo.tsx';
import { useChannelFilter } from './useChannelFilter.ts';

/**
 * いま放送中の番組をチャンネルごとに並べる（視聴ページの右側とトップページのサイドパネル）。
 * 放送していないチャンネルは出さない
 */
export const OnAirList = ({ currentChannelId }: { currentChannelId?: number }) => {
  const broadcasting = useBroadcasting();
  const { isShown } = useChannelFilter();
  const now = useNow(30 * 1000);

  const items = (broadcasting.data ?? []).flatMap(({ channel, programs }) => {
    const program = programs.find((p) => p.startAt <= now && now < p.endAt);
    return program && isShown(channel.id) ? [{ channel, program }] : [];
  });

  if (broadcasting.error) return <p className="error">{broadcasting.error.message}</p>;
  if (!broadcasting.data) return <p className="muted">読み込み中…</p>;

  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {items.map(({ channel, program }) => {
        const progress = (now - program.startAt) / (program.endAt - program.startAt);
        return (
          <li key={channel.id}>
            <Link
              to={`/live/${channel.id}`}
              className={cn(
                'flex gap-3 rounded-lg p-2 text-inherit no-underline hover:bg-accent',
                channel.id === currentChannelId && 'bg-accent',
              )}
            >
              <ChannelLogo
                channelId={channel.id}
                name={channel.name}
                hasLogo={channel.hasLogoData}
              />
              <div className="min-w-0 flex-1">
                <p className="truncate text-xs text-muted-foreground">
                  {channel.name}　{formatTime(program.startAt)}〜{formatTime(program.endAt)}
                </p>
                <p className="line-clamp-2 text-sm font-semibold leading-snug">{program.name}</p>
                {program.description && (
                  <p className="line-clamp-2 text-xs text-muted-foreground">
                    {program.description}
                  </p>
                )}
                <div className="mt-1 h-0.5 overflow-hidden rounded bg-border">
                  <div className="h-full bg-primary" style={{ width: `${progress * 100}%` }} />
                </div>
              </div>
            </Link>
          </li>
        );
      })}
    </ul>
  );
};
