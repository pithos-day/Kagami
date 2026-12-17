import { useVirtualizer } from '@tanstack/react-virtual';
import { cn } from 'cn';
import { ArrowDown, ChevronDown, Ellipsis, MessageSquareText } from 'lucide-react';
import {
  memo,
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu.tsx';
import { type MessageKey, t } from '../../i18n/index.ts';
import { copyText } from '../../lib/clipboard.ts';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { beforeProgramSetting } from '../player/playerPrefs.ts';
import { formatClock, formatProgramTime, type Range, rangesFrom } from '../player/timeline.ts';
import {
  COMMENT_COLUMNS,
  type CommentBadge,
  type CommentColumns,
  commentBadge,
  commentForce,
  commentRowHeight,
  commentsInRanges,
  displayUserId,
  estimateCommentLines,
  lastIndexAtOrBefore,
  rawNicoId,
} from './commentList.ts';
import { useCommentColumns, useCommentListOpen } from './commentListSettings.ts';
import { type NicoUser, useNicoUsers } from './nicoUsers.ts';
import type { JikkyoComment } from './socket.ts';
import { loadCommentFonts, measureCommentLines, resetTextMeasure } from './textMeasure.ts';

/** 再生位置に合わせて描き直す間隔 */
const TICK_MS = 500;
/** 「コピーしました」を出しておく時間 */
const NOTICE_MS = 1500;
/** 見えている行の上下に余分に描く行の数（速くスクロールしても空白が見えないように） */
const OVERSCAN = 15;
/** 本文を折り返さず 1 行で切る画面の幅（行の max-sm:truncate と同じ） */
const SINGLE_LINE_QUERY = '(width < 40rem)';

const COLUMN_LABEL = {
  no: 'commentList.column.no',
  icon: 'commentList.column.icon',
  name: 'commentList.column.name',
  userId: 'commentList.column.userId',
  badge: 'commentList.column.badge',
  time: 'commentList.column.time',
} as const satisfies Record<keyof CommentColumns, MessageKey>;

/** 本文以外の列の幅（rem）。本文は残りを使う */
const COLUMN_REM = {
  no: 3.5,
  icon: 2,
  name: 6.5,
  userId: 6.5,
  badge: 2,
  time: 4.75,
} as const satisfies Record<keyof CommentColumns, number>;
/** 本文の列の最小の幅（rem） */
const BODY_MIN_REM = 8;
/** 本文のセルの左右の余白（CELL の px-2） */
const BODY_PADDING_REM = 1;

/** 列の幅。行ごとに同じ幅にして、列をそろえる */
const columnTemplate = (columns: CommentColumns) => {
  const width = (column: keyof CommentColumns) => columns[column] && `${COLUMN_REM[column]}rem`;
  return [
    width('no'),
    `minmax(${BODY_MIN_REM}rem,1fr)`,
    width('icon'),
    width('name'),
    width('userId'),
    width('badge'),
    width('time'),
  ]
    .filter(Boolean)
    .join(' ');
};

/** 1rem の px（Kagami は 16px ではない） */
const rootRem = () => Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;

/** リストの幅が width（px）のときの、本文の折り返す幅（px） */
const bodyTextWidth = (columns: CommentColumns, width: number, rem: number) => {
  let fixed = 0;
  for (const column of COMMENT_COLUMNS) if (columns[column]) fixed += COLUMN_REM[column];
  return Math.max(BODY_MIN_REM * rem, width - fixed * rem) - BODY_PADDING_REM * rem;
};

/**
 * 測った行の高さ（コメントの key ごと）。リストを閉じても残し、開き直したときに測り直さずに済ませる
 * （測り直すたびに高さの合計が変わり、スクロールバーのつまみがずれる）。
 * 本文の幅が変わったら（layout が変わったら）捨てる
 */
type RowSizes = {
  comments: readonly JikkyoComment[];
  layout: string;
  sizes: Map<string | number | bigint, number>;
};

/** セルの余白（列の間を空ける） */
const CELL = 'px-2 py-1';

/** バッジは 1 文字にそろえ、色でも見分けられるようにする。何の略かは title で出す */
const BADGE = {
  premium: {
    label: 'commentList.badge.premium',
    title: 'commentList.badge.premium.title',
    className: 'bg-amber-500/15 text-amber-600 dark:text-amber-300',
  },
  general: {
    label: 'commentList.badge.general',
    title: 'commentList.badge.general.title',
    className: 'bg-muted-foreground/15 text-muted-foreground',
  },
  'nx-jikkyo': {
    label: 'commentList.badge.nx',
    title: 'commentList.badge.nx.title',
    className: 'bg-sky-500/15 text-sky-600 dark:text-sky-300',
  },
} as const satisfies Record<
  CommentBadge,
  { label: MessageKey; title: MessageKey; className: string }
>;

export type CommentListFeed = {
  /** 時刻順のコメント（ライブでは受信するたびに増える。TICK_MS ごとに読み直す） */
  comments: readonly JikkyoComment[];
  loading: boolean;
};

/**
 * 実況コメントのリスト。視聴ページの右側（スマホでは番組情報の下）に出す。
 * 左から「番号・本文・アイコン・名前・ユーザー ID・バッジ・時間」の順に並べ、本文以外は「…」から出し入れする。
 * 時間は番組の開始（programStart）から数え、押すとそこへ動く。それ以外を押すと本文をコピーする。
 * ライブ（live）では、見た区間か録画で巻き戻せる区間（handle の ranges）のコメントだけを出す。
 * 番組の開始より前を出さない設定なら、番組の開始からにする
 */
export const CommentList = ({
  feed,
  programStart,
  handle,
  live = false,
  height,
}: {
  feed: CommentListFeed;
  programStart: number | undefined;
  handle: RefObject<PlaybackHandle | undefined>;
  live?: boolean;
  /** 開いたときの高さ（px）。プレイヤーと同じ高さにそろえる。なければ決まった高さにする */
  height?: number;
}) => {
  const [open, setOpen] = useCommentListOpen();
  const [columns, toggleColumn] = useCommentColumns();
  const beforeProgram = beforeProgramSetting.use();
  const [, setTick] = useState(0);
  useEffect(() => {
    const id = setInterval(() => setTick((n) => n + 1), TICK_MS);
    return () => clearInterval(id);
  }, []);

  // プレイヤーは画質を変えたり録画から再生し直したりするたびに作り直され、その間は handle がない。
  // その間は最後に読んだ再生位置と区間のまま出す（実況チャンネルが替わったら忘れる）
  const last = useRef<{
    comments: readonly JikkyoComment[];
    wall?: number;
    ranges?: Range[];
  }>({ comments: feed.comments });
  if (last.current.comments !== feed.comments) last.current = { comments: feed.comments };
  const playback = handle.current;
  if (playback) {
    last.current.wall = playback.wallTime() ?? last.current.wall;
    if (playback.ranges) last.current.ranges = playback.ranges();
  }
  const { wall } = last.current;
  const ranges =
    last.current.ranges && !beforeProgram && programStart !== undefined
      ? rangesFrom(last.current.ranges, programStart)
      : last.current.ranges;
  // ライブでプレイヤーの準備ができる前は、どこまで見たか分からないので読み込み中にする
  const waiting = live && ranges === undefined;
  let shown = feed.comments;
  if (live) shown = ranges ? commentsInRanges(feed.comments, ranges) : [];
  const loading = feed.loading || waiting;
  const force = commentForce(shown, wall ?? Date.now());

  // 録画や実況チャンネルが替わったら（key が別物になるので）忘れる
  const rowSizes = useRef<RowSizes>(undefined);
  if (rowSizes.current?.comments !== feed.comments) {
    rowSizes.current = { comments: feed.comments, layout: '', sizes: new Map() };
  }

  const [notice, setNotice] = useState<string>();
  const noticeTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(noticeTimer.current), []);
  const flash = useCallback((message: string) => {
    setNotice(message);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(undefined), NOTICE_MS);
  }, []);

  return (
    <section
      className="flex flex-col overflow-hidden rounded-xl bg-card text-card-foreground ring-1 ring-foreground/10"
      style={open && height ? { height } : undefined}
    >
      <div className="flex shrink-0 items-center gap-1 py-1.5 pr-2 pl-3">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-2 border-0 bg-transparent p-0 py-1 text-left"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
        >
          <ChevronDown
            className={cn('size-5 shrink-0 transition-transform', open && 'rotate-180')}
            aria-hidden
          />
          <h2 className="m-0 shrink-0 text-base font-bold">{t('commentList.title')}</h2>
          <span className="min-w-0 truncate text-xs text-muted-foreground tabular-nums">
            {notice ??
              (loading && shown.length === 0
                ? t('commentList.loading')
                : t('commentList.summary', {
                    count: shown.length.toLocaleString(),
                    force,
                  }))}
          </span>
        </button>
        <DropdownMenu>
          <DropdownMenuTrigger
            className="grid size-8 shrink-0 place-items-center rounded-full border-0 bg-transparent p-0 text-muted-foreground hover:bg-accent hover:text-foreground"
            aria-label={t('commentList.menu')}
            title={t('commentList.menu')}
          >
            <Ellipsis className="size-5" aria-hidden />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>{t('commentList.columns')}</DropdownMenuLabel>
            {COMMENT_COLUMNS.map((column) => (
              <DropdownMenuCheckboxItem
                key={column}
                checked={columns[column]}
                onCheckedChange={(checked) => toggleColumn(column, checked)}
                // 続けて切り替えられるように、選んでもメニューを閉じない
                onSelect={(e) => e.preventDefault()}
              >
                {t(COLUMN_LABEL[column])}
              </DropdownMenuCheckboxItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {open && (
        <CommentRows
          comments={shown}
          loading={loading}
          wall={wall}
          columns={columns}
          programStart={programStart}
          handle={handle}
          flash={flash}
          fill={height !== undefined}
          rowSizes={rowSizes.current}
        />
      )}
    </section>
  );
};

const CommentRows = ({
  comments,
  loading,
  wall,
  columns,
  programStart,
  handle,
  flash,
  fill,
  rowSizes,
}: {
  fill: boolean;
  rowSizes: RowSizes;
  comments: readonly JikkyoComment[];
  loading: boolean;
  wall: number | undefined;
  columns: CommentColumns;
  programStart: number | undefined;
  handle: RefObject<PlaybackHandle | undefined>;
  flash: (message: string) => void;
}) => {
  const scrollRef = useRef<HTMLDivElement>(null);
  // 再生位置を追いかけるか。自分でスクロールしたら止め、「現在位置へ戻る」で戻す
  const [following, setFollowing] = useState(true);
  const stopFollowing = () => setFollowing(false);
  const anchor = wall === undefined ? comments.length - 1 : lastIndexAtOrBefore(comments, wall);

  // 数千〜数万行になるので、見えている行とその上下だけを描く。
  // 行の高さは本文の折り返しで変わるので、描く前は本文の幅とフォントから求め、描いたら測って直す。
  // 本文の折り返す幅。スマホでは折り返さないので undefined（1 行）にする
  const [listWidth, setListWidth] = useState<{
    width: number;
    singleLine: boolean;
    font: string;
    rem: number;
  }>();
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const update = () => {
      const style = getComputedStyle(el);
      setListWidth({
        width: el.clientWidth,
        singleLine: matchMedia(SINGLE_LINE_QUERY).matches,
        font: `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`,
        rem: rootRem(),
      });
    };
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  const rem = listWidth?.rem ?? 16;
  const textWidth =
    listWidth && !listWidth.singleLine
      ? bodyTextWidth(columns, listWidth.width, listWidth.rem)
      : undefined;
  const font = listWidth?.font;
  const layout = listWidth ? `${textWidth}/${rem}` : undefined;

  // 本文に使う文字のフォントを読み込み、読み込めたら測り直す（読み込む前は代わりのフォントで測っている）
  const [fontVersion, setFontVersion] = useState(0);
  useEffect(() => {
    if (!font || textWidth === undefined) return;
    let active = true;
    loadCommentFonts(comments, font).then(
      (loaded) => {
        if (!loaded || !active) return;
        resetTextMeasure();
        setFontVersion((v) => v + 1);
      },
      () => {},
    );
    return () => {
      active = false;
    };
  }, [comments, font, textWidth]);

  // getItemKey が変わると全行の位置を計算し直すので、コメントが替わったときだけ作り直す
  const getItemKey = useCallback((i: number) => comments[i].key, [comments]);
  // 描く前の行の高さを、本文の幅とフォントから求める。
  // 外れると、測ったときに高さの合計が変わってスクロールバーのつまみがずれる
  const computeSize = useCallback(
    (text: string) =>
      commentRowHeight(
        font && textWidth !== undefined
          ? measureCommentLines(text, font, textWidth)
          : estimateCommentLines(text, textWidth, rem),
        rem,
      ),
    [font, textWidth, rem],
  );
  // 測ったことがあれば、その高さを使う
  const estimateSize = useCallback(
    (i: number) => rowSizes.sizes.get(comments[i].key) ?? computeSize(comments[i].text),
    [comments, rowSizes, computeSize],
  );
  const virtualizer = useVirtualizer({
    count: comments.length,
    getScrollElement: () => scrollRef.current,
    estimateSize,
    overscan: OVERSCAN,
    getItemKey,
    // 行の高さは 26.25px のように端数が出るので、丸めずに測る（既定の測り方は整数に丸める）。
    // 求めた高さとの差が丸めの誤差くらいなら、求めた高さにそろえる（ずらさない）。
    // 測った高さは、リストを閉じて開き直したときのために覚えておく
    measureElement: (el, entry) => {
      const comment = comments[Number(el.getAttribute('data-index'))];
      const measured = entry?.borderBoxSize[0]?.blockSize ?? el.getBoundingClientRect().height;
      if (!comment) return measured;
      const computed = computeSize(comment.text);
      const size = Math.abs(measured - computed) < 0.5 ? computed : measured;
      rowSizes.sizes.set(comment.key, size);
      return size;
    },
    // 再生に合わせたスクロールを描画の中から呼ぶので、flushSync を使わない
    useFlushSync: false,
  });
  const items = virtualizer.getVirtualItems();

  // 本文の幅が変わったら、測った高さを捨てて求め直し、描いている行を測り直す。
  // フォントを読み込んだとき（fontVersion）も、描く前の行の高さを求め直す
  // biome-ignore lint/correctness/useExhaustiveDependencies: fontVersion は求め直すきっかけにだけ使う
  useLayoutEffect(() => {
    if (layout === undefined) return;
    if (rowSizes.layout !== layout) {
      rowSizes.layout = layout;
      rowSizes.sizes.clear();
    }
    virtualizer.measure();
    for (const el of virtualizer.elementsCache.values()) virtualizer.measureElement(el);
  }, [layout, rowSizes, virtualizer, fontVersion]);

  // 再生位置のコメントが一番下に来るようにスクロールする
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!following || !el) return;
    // 本文を選んでいる間は動かさない（選んだところがずれる）
    const selection = window.getSelection();
    if (selection && !selection.isCollapsed && el.contains(selection.anchorNode)) return;
    if (anchor < 0) el.scrollTop = 0;
    else virtualizer.scrollToIndex(anchor, { align: 'end' });
  });

  // 名前とアイコンは、出す列があるときだけ、描いている行の分だけ引く（既定ではニコニコに問い合わせない）
  const wantUsers = columns.name || columns.icon;
  const userIds = useMemo(() => {
    if (!wantUsers) return [];
    const ids = new Set<string>();
    for (const item of items) {
      const id = rawNicoId(comments[item.index]?.userId);
      if (id) ids.add(id);
    }
    return [...ids];
  }, [comments, items, wantUsers]);
  const users = useNicoUsers(userIds, wantUsers);

  const seek = useCallback(
    (at: number) => {
      handle.current?.seek(at);
      setFollowing(true);
    },
    [handle],
  );
  const copy = useCallback(
    (text: string) => {
      // 文字を選んでいるときは、選んだところをコピーできるように何もしない
      if (window.getSelection()?.toString()) return;
      copyText(text).then(
        () => flash(t('commentList.copied')),
        () => flash(t('commentList.copyFailed')),
      );
    },
    [flash],
  );

  const template = columnTemplate(columns);
  const timeLabel = (at: number) =>
    programStart === undefined ? formatClock(at) : formatProgramTime((at - programStart) / 1000);

  return (
    <div className={cn('relative border-t border-foreground/10', fill && 'min-h-0 flex-1')}>
      {/* 自分でスクロールしたか知るためだけに、ホイールなどの操作を見る */}
      {/* biome-ignore lint/a11y/noStaticElementInteractions: スクロールの操作を見るだけで、操作の対象ではない */}
      <div
        ref={scrollRef}
        className={cn(
          'overflow-auto overscroll-contain text-sm',
          fill ? 'h-full' : 'h-80 max-sm:h-64',
        )}
        onWheel={stopFollowing}
        onTouchMove={stopFollowing}
        onKeyDown={(e) => {
          if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End'].includes(e.key))
            stopFollowing();
        }}
        // スクロールバーをつかんだとき
        onPointerDown={(e) => {
          if (e.target === e.currentTarget) stopFollowing();
        }}
      >
        {comments.length === 0 ? (
          <div className="grid h-full place-items-center p-4 text-center text-muted-foreground">
            {loading ? (
              <span className="flex animate-pulse flex-col items-center gap-2">
                <MessageSquareText className="size-6" aria-hidden />
                {t('commentList.loading')}
              </span>
            ) : (
              t('commentList.empty')
            )}
          </div>
        ) : (
          <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
            {items.map((item) => {
              const c = comments[item.index];
              if (!c) return null;
              const id = rawNicoId(c.userId);
              return (
                <CommentRow
                  key={item.key}
                  index={item.index}
                  start={item.start}
                  measure={virtualizer.measureElement}
                  comment={c}
                  columns={columns}
                  template={template}
                  time={timeLabel(c.at)}
                  user={id === undefined ? undefined : (users.get(id) ?? undefined)}
                  onSeek={seek}
                  onCopy={copy}
                />
              );
            })}
          </div>
        )}
      </div>
      {!following && comments.length > 0 && (
        <button
          type="button"
          className="absolute bottom-2 left-1/2 flex -translate-x-1/2 items-center gap-1 rounded-full border-0 bg-primary px-3 py-1 text-xs text-primary-foreground shadow-md"
          onClick={() => setFollowing(true)}
        >
          <ArrowDown className="size-3.5" aria-hidden />
          {t('commentList.follow')}
        </button>
      )}
    </div>
  );
};

const CommentRow = memo(
  ({
    index,
    start,
    measure,
    comment,
    columns,
    template,
    time,
    user,
    onSeek,
    onCopy,
  }: {
    index: number;
    /** 行の上端の位置（px） */
    start: number;
    /** 描いた行の高さを測らせる */
    measure: (el: HTMLElement | null) => void;
    comment: JikkyoComment;
    columns: CommentColumns;
    template: string;
    time: string;
    user: NicoUser | undefined;
    onSeek: (at: number) => void;
    onCopy: (text: string) => void;
  }) => {
    const badge = commentBadge(comment);
    const userId = displayUserId(comment.userId);
    const [iconFailed, setIconFailed] = useState(false);
    return (
      // 行を押したら本文をコピーする（キーボードでは本文を選んでコピーできる）
      // biome-ignore lint/a11y/useKeyWithClickEvents: コピーは補助の操作で、文字の選択でもできる
      // biome-ignore lint/a11y/noStaticElementInteractions: 同上
      <div
        ref={measure}
        data-index={index}
        className="absolute top-0 left-0 grid w-full cursor-pointer hover:bg-accent/60"
        style={{ transform: `translateY(${start}px)`, gridTemplateColumns: template }}
        onClick={() => onCopy(comment.text)}
      >
        {columns.no && (
          <span
            className={cn(CELL, 'text-right text-xs leading-5 text-muted-foreground tabular-nums')}
          >
            {comment.no ?? ''}
          </span>
        )}
        <span
          className={cn(
            CELL,
            'min-w-0 leading-5 break-words whitespace-pre-wrap max-sm:truncate max-sm:whitespace-pre',
          )}
        >
          {comment.text}
        </span>
        {columns.icon && (
          <span className={cn(CELL, 'px-1.5')}>
            {user?.icon && !iconFailed && (
              <img
                src={user.icon}
                alt=""
                className="size-5 rounded-full object-cover"
                loading="lazy"
                referrerPolicy="no-referrer"
                onError={() => setIconFailed(true)}
              />
            )}
          </span>
        )}
        {columns.name && (
          <span
            className={cn(CELL, 'truncate text-xs leading-5 text-muted-foreground')}
            title={user?.name}
          >
            {user?.name ?? ''}
          </span>
        )}
        {columns.userId && (
          <span
            className={cn(CELL, 'truncate text-xs leading-5 text-muted-foreground')}
            title={userId}
          >
            {userId ?? ''}
          </span>
        )}
        {columns.badge && (
          <span className={cn(CELL, 'flex justify-center px-1 pt-1.5')}>
            {badge && (
              <span
                className={cn(
                  'grid size-4 place-items-center rounded text-[0.65rem] leading-none font-bold',
                  BADGE[badge].className,
                )}
                title={t(BADGE[badge].title)}
              >
                {t(BADGE[badge].label)}
              </span>
            )}
          </span>
        )}
        {columns.time && (
          <button
            type="button"
            className={cn(
              CELL,
              'flex items-start justify-end rounded-none border-0 bg-transparent text-xs leading-5 text-muted-foreground tabular-nums hover:text-foreground hover:underline',
            )}
            title={t('commentList.jump')}
            onClick={(e) => {
              e.stopPropagation();
              onSeek(comment.at);
            }}
          >
            {time}
          </button>
        )}
      </div>
    );
  },
);
