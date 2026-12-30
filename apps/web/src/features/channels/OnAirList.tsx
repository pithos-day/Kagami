import { cn } from 'cn';
import { MessageSquareOff, MessageSquareText, TriangleAlert } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import {
  type LiveThumbnail,
  liveThumbnailUrl,
  type ReceptionWarning,
  useLiveThumbnails,
} from '../../api/kagami/liveThumbnails.ts';
import { t } from '../../i18n/index.ts';
import { formatTime } from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { type OnAirJikkyo, onAirJikkyo } from '../jikkyo/match.ts';
import { useJikkyoChannels } from '../jikkyo/useJikkyo.ts';
import { ChannelLogo } from './ChannelLogo.tsx';
import {
  nextProgramEnd,
  onAirItems,
  type PinnedThumbnail,
  pinThumbnails,
  programProgress,
} from './onAir.ts';
import { receptionLabel } from './reception.ts';
import { useChannelFilter } from './useChannelFilter.ts';

/**
 * いま放送中の番組をチャンネルごとに並べる（視聴ページの右側とトップページのサイドパネル）。
 * 放送していない本チャンネルは「放送休止中」として出す。
 * server がサムネイルを集めていれば、ロゴの位置にサムネイルを出して、ロゴは局名の左に小さく出す。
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
  // サムネイルを集めていない（設定で止めている、チューナーが足りない）ときは、ロゴだけの並びにする
  const live = useLiveThumbnails().data;
  const thumbnails = live?.thumbnails;
  const withThumbnails = (thumbnails?.length ?? 0) > 0;

  const items = onAirItems(broadcasting.data ?? [], channels.data, now, { isShown, isMain });

  // 出すサムネイルは番組ごとに 1 枚に固定する（取り直されるたびに絵が変わると落ち着かない）。
  // 前に選んだものを覚えておき、番組が変わったチャンネルだけ、新しい番組の 1 枚が届いたときに替える。ページを開き直すと選び直す
  const pinned = useRef(new Map<number, PinnedThumbnail<LiveThumbnail>>());
  pinned.current = pinThumbnails(
    pinned.current,
    thumbnails,
    items.flatMap(({ channel, program }) =>
      program ? [{ channelId: channel.id, startAt: program.startAt }] : [],
    ),
  );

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
  if (!broadcasting.data) return <p className="muted">{t('common.loading')}</p>;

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
            {withThumbnails ? (
              <OnAirThumbnail
                channel={channel}
                thumbnail={pinned.current.get(channel.id)?.thumbnail}
              />
            ) : (
              <ChannelLogo
                channelId={channel.id}
                name={channel.name}
                hasLogo={channel.hasLogoData}
              />
            )}
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                {withThumbnails && (
                  <ChannelLogo
                    channelId={channel.id}
                    name={channel.name}
                    hasLogo={channel.hasLogoData}
                    className="h-4 rounded-sm text-[0.5rem]"
                  />
                )}
                <p className="min-w-0 truncate">
                  {channel.name}
                  {program && `　${formatTime(program.startAt)}〜${formatTime(program.endAt)}`}
                </p>
                {jikkyo && <JikkyoBadge jikkyo={jikkyo} />}
                {program && <ReceptionBadge warning={receptionOf(live?.reception, channel.id)} />}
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

/**
 * チャンネルに出すサムネイル。まだ取れていない・放送休止中・読めなかったときは、同じ大きさの枠にロゴを出す
 * （サムネイルが取れたときに行の高さや文字の位置が動かないようにする）
 */
const OnAirThumbnail = ({
  channel,
  thumbnail,
}: {
  channel: { id: number; name: string; hasLogoData: boolean };
  thumbnail: LiveThumbnail | undefined;
}) => {
  // 読めなかったサムネイルの取った時刻。取り直されたら（時刻が変わったら）また読む
  const [failedAt, setFailedAt] = useState<number>();
  // 行が高くなっても縦に引き伸ばされないよう、上に寄せて 16:9 のままにする
  const box = 'aspect-video w-[6.5rem] shrink-0 self-start overflow-hidden rounded-md';
  if (!thumbnail || thumbnail.at === failedAt) {
    return (
      <span className={cn(box, 'flex items-center justify-center bg-muted/50')}>
        <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
      </span>
    );
  }
  return (
    <img
      className={cn(box, 'object-cover')}
      src={liveThumbnailUrl(thumbnail)}
      alt=""
      onError={() => setFailedAt(thumbnail.at)}
    />
  );
};

const receptionOf = (warnings: readonly ReceptionWarning[] | undefined, channelId: number) =>
  warnings?.find((w) => w.channelId === channelId);

/** 押して出した説明を、何もしなくても消すまでの時間 */
const RECEPTION_NOTE_MS = 5000;

/**
 * 受信が続けて悪いチャンネルに出す印（サムネイルを取るついでに測ったもの）。良いときは何も出さない。
 * 重ねるか押すと、理由が出る。行そのものがリンク（ボタン）なので、
 * 印を押したときはチャンネルを開かずに説明だけ出す（タッチの画面では重ねられない）
 */
const ReceptionBadge = ({ warning }: { warning: ReceptionWarning | undefined }) => {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const id = setTimeout(() => setOpen(false), RECEPTION_NOTE_MS);
    return () => clearTimeout(id);
  }, [open]);
  if (!warning) return null;
  const label = receptionLabel(warning);
  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: 説明は title と aria-label でも読める。行がリンクなので、中にボタンは置けない
    <span
      role="img"
      title={label}
      aria-label={label}
      className="relative flex shrink-0 items-center"
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        setOpen((v) => !v);
      }}
    >
      <TriangleAlert
        className={cn('size-3.5', warning.level === 'bad' ? 'text-red-500' : 'text-amber-400')}
        aria-hidden
      />
      {open && (
        // 狭い画面で左にはみ出さないよう、幅を抑えて折り返す
        <span className="absolute top-full right-0 z-10 mt-1 w-max max-w-52 rounded-md border bg-popover px-2 py-1 text-xs text-popover-foreground shadow-md">
          {label}
        </span>
      )}
    </span>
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
