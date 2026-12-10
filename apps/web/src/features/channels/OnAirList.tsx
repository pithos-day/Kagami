import { cn } from 'cn';
import { MessageSquareOff, MessageSquareText } from 'lucide-react';
import { useEffect } from 'react';
import { Link } from 'react-router';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import { t } from '../../i18n/index.ts';
import { formatTime } from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { type OnAirJikkyo, onAirJikkyo } from '../jikkyo/match.ts';
import { useJikkyoChannels } from '../jikkyo/useJikkyo.ts';
import { ChannelLogo } from './ChannelLogo.tsx';
import { nextProgramEnd, onAirItems, programProgress } from './onAir.ts';
import { useChannelFilter } from './useChannelFilter.ts';

/**
 * いま放送中の番組をチャンネルごとに並べる（視聴ページの右側とトップページのサイドパネル）。
 * 放送していない本チャンネルは「放送休止中」として出す。
 * onSelect を渡すと、視聴ページへ移る代わりに選んだチャンネルを知らせる（TV のリモコン）
 */
export const OnAirList = ({
  currentChannelId,
  onSelect,
  disabled,
}: {
  currentChannelId?: number;
  onSelect?: (channelId: number) => void;
  /** onSelect を使うときに、選べなくする */
  disabled?: boolean;
}) => {
  const broadcasting = useBroadcasting();
  const jikkyoChannels = useJikkyoChannels();
  const channels = useChannels();
  const { isShown, isMain } = useChannelFilter();
  const now = useNow(30 * 1000);

  const items = onAirItems(broadcasting.data ?? [], channels.data, now, { isShown, isMain });

  // 番組が終わったらすぐ再取得して次の番組を取る（定期の再取得を待たない）
  const { dataUpdatedAt, refetch } = broadcasting;
  const nextEnd = nextProgramEnd(
    items.flatMap(({ program }) => (program ? [program] : [])),
    dataUpdatedAt,
  );
  useEffect(() => {
    if (nextEnd === undefined) return;
    const id = setTimeout(() => refetch(), Math.max(0, nextEnd - Date.now()));
    return () => clearTimeout(id);
  }, [nextEnd, refetch]);

  if (broadcasting.error) return <p className="error">{broadcasting.error.message}</p>;
  if (!broadcasting.data) return <p className="muted">読み込み中…</p>;

  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {items.map(({ channel, program }) => {
        const jikkyo =
          program &&
          onAirJikkyo({ ...program, channelType: channel.channelType }, jikkyoChannels.data);
        const className = cn(
          'flex w-full gap-3 rounded-lg p-2 text-left text-inherit no-underline hover:bg-accent disabled:opacity-50 disabled:hover:bg-transparent',
          channel.id === currentChannelId && 'bg-accent',
        );
        const content = (
          <>
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <p className="min-w-0 truncate">
                  {channel.name}
                  {program && `　${formatTime(program.startAt)}〜${formatTime(program.endAt)}`}
                </p>
                {jikkyo && <JikkyoBadge jikkyo={jikkyo} />}
              </div>
              <p className="line-clamp-2 text-sm font-semibold leading-snug">
                {program?.name ?? t('live.offAir')}
              </p>
              {program?.description && (
                <p className="line-clamp-2 text-xs text-muted-foreground">{program.description}</p>
              )}
              {program && (
                <div className="mt-1 h-0.5 overflow-hidden rounded bg-border">
                  <div
                    className="h-full bg-primary"
                    style={{ width: `${programProgress(program, now) * 100}%` }}
                  />
                </div>
              )}
            </div>
          </>
        );
        return (
          <li key={channel.id}>
            {onSelect ? (
              <button
                type="button"
                className={className}
                disabled={disabled}
                aria-current={channel.id === currentChannelId || undefined}
                onClick={() => onSelect(channel.id)}
              >
                {content}
              </button>
            ) : (
              <Link to={`/live/${channel.id}`} className={className}>
                {content}
              </Link>
            )}
          </li>
        );
      })}
    </ul>
  );
};

/** コメント実況の有無と、あれば勢い（1 分あたりのコメント数） */
const JikkyoBadge = ({ jikkyo }: { jikkyo: OnAirJikkyo }) => {
  if (!jikkyo.available) {
    const label = t('comments.onAir.unavailable');
    return (
      <span
        role="img"
        title={label}
        aria-label={label}
        className="flex shrink-0 items-center opacity-60"
      >
        <MessageSquareOff className="size-3.5" aria-hidden />
      </span>
    );
  }
  const label =
    jikkyo.force === null
      ? t('comments.onAir.available')
      : t('comments.onAir.force', { force: jikkyo.force });
  return (
    <span
      role="img"
      title={label}
      aria-label={label}
      className={cn(
        'flex shrink-0 items-center gap-0.5 tabular-nums',
        jikkyo.hot && 'font-semibold text-primary',
      )}
    >
      <MessageSquareText className="size-3.5" aria-hidden />
      {jikkyo.force !== null && <span aria-hidden>{jikkyo.force}</span>}
    </span>
  );
};
