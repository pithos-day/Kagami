import { MINUTE_MS } from '../../lib/time.ts';
import type { Range } from '../player/timeline.ts';

/**
 * 実況コメントのリストに出すものを決める。
 * ユーザー ID の形で、どこで投稿されたコメントかを見分ける（NX-Jikkyo のスレッドで確かめた形）
 * - nicolive:a:<英数字>: ニコニコ実況の 184（匿名）
 * - nicolive:<数字>: ニコニコ実況の生 ID（名前とアイコンを引ける）
 * - それ以外（16 進数のハッシュ）: NX-Jikkyo で直接投稿されたもの
 */

const NICOLIVE_PREFIX = 'nicolive:';
const RAW_NICO_ID = /^nicolive:([0-9]+)$/;

export type CommentOrigin = 'niconico' | 'nx-jikkyo';

/** どこで投稿されたコメントか。ユーザー ID がない（古い録画のコメント）なら undefined */
export const commentOrigin = (userId: string | undefined): CommentOrigin | undefined => {
  if (!userId) return undefined;
  return userId.startsWith(NICOLIVE_PREFIX) ? 'niconico' : 'nx-jikkyo';
};

/** 生 ID でコメントしたニコニコのユーザーの ID（数字）。184 や NX-Jikkyo のコメントなら undefined */
export const rawNicoId = (userId: string | undefined) => userId?.match(RAW_NICO_ID)?.[1];

/** リストに出すユーザー ID（どこで投稿されたかはバッジで分かるので nicolive: は外す） */
export const displayUserId = (userId: string | undefined) =>
  userId?.startsWith(NICOLIVE_PREFIX) ? userId.slice(NICOLIVE_PREFIX.length) : userId;

/** バッジ。ニコニコはプレミアム会員か一般会員かも分ける */
export type CommentBadge = 'premium' | 'general' | 'nx-jikkyo';

export const commentBadge = (comment: {
  userId?: string;
  premium?: boolean;
}): CommentBadge | undefined => {
  const origin = commentOrigin(comment.userId);
  if (origin === 'niconico') return comment.premium ? 'premium' : 'general';
  return origin;
};

/** comments（時刻順）のうち、時刻が at 以下の最後のコメントの位置。なければ -1 */
export const lastIndexAtOrBefore = (comments: readonly { at: number }[], at: number) => {
  let lo = 0;
  let hi = comments.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (comments[mid].at <= at) lo = mid + 1;
    else hi = mid;
  }
  return lo - 1;
};

/** 勢い（コメント/分）。再生位置 at までの 1 分間に投稿されたコメントの数 */
export const commentForce = (comments: readonly { at: number }[], at: number) =>
  lastIndexAtOrBefore(comments, at) - lastIndexAtOrBefore(comments, at - MINUTE_MS);

/**
 * ライブで、見た区間か録画で巻き戻せる区間（ranges）に投稿されたコメントだけにする。
 * 時刻順の comments から、時刻順のまま取り出す
 */
export const commentsInRanges = <C extends { at: number }>(
  comments: readonly C[],
  ranges: readonly Range[],
): C[] => {
  if (ranges.length === 0) return [];
  return comments.filter((c) => ranges.some((r) => r.from <= c.at && c.at < r.to));
};

/** リストに出す列（本文はいつも出す）。並びは画面の左から */
export const COMMENT_COLUMNS = ['no', 'icon', 'name', 'userId', 'badge', 'time'] as const;

export type CommentColumn = (typeof COMMENT_COLUMNS)[number];

export type CommentColumns = Record<CommentColumn, boolean>;

export const DEFAULT_COMMENT_COLUMNS: CommentColumns = {
  no: false,
  icon: false,
  name: false,
  userId: false,
  badge: false,
  time: true,
};

/** 保存された列の設定を読む。壊れていたり足りない項目は既定にする */
export const parseCommentColumns = (stored: string | null): CommentColumns => {
  let value: Partial<Record<string, unknown>> = {};
  try {
    const parsed: unknown = stored ? JSON.parse(stored) : {};
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      value = parsed as Record<string, unknown>;
    }
  } catch {
    // 既定を使う
  }
  const columns = { ...DEFAULT_COMMENT_COLUMNS };
  for (const key of COMMENT_COLUMNS) {
    const v = value[key];
    if (typeof v === 'boolean') columns[key] = v;
  }
  return columns;
};

/**
 * 行の大きさ（rem）。CommentList の行に合わせる。
 * 本文の文字は text-sm、1 行の高さは leading-5、行の上下の余白は py-1
 */
const BODY_FONT_REM = 0.875;
const LINE_REM = 1.25;
const ROW_PADDING_REM = 0.5;

/** 本文が lines 行のときの行の高さ（px）。rem は 1rem の px */
export const commentRowHeight = (lines: number, rem: number) =>
  (ROW_PADDING_REM + LINE_REM * Math.max(1, lines)) * rem;

/** 半角の文字の幅（全角の何倍か）のおおよそ */
const HALF_WIDTH = 0.55;

/** 半角で描かれる文字か（ラテン文字・記号と半角カナ） */
const isHalfWidth = (code: number) => code < 0x0370 || (code >= 0xff61 && code <= 0xff9f);

/**
 * 本文を幅 width（px）に折り返したときの行数のおおよそ。
 * フォントが分かる前に使う（分かったら textMeasure.ts で文字の幅を測って数える）。
 * 幅が分からなければ 1 行とみなす
 */
export const estimateCommentLines = (text: string, width: number | undefined, rem: number) => {
  if (!width || width <= 0) return 1;
  const fontPx = BODY_FONT_REM * rem;
  let lines = 0;
  for (const paragraph of text.split('\n')) {
    let px = 0;
    for (const char of paragraph) {
      px += (isHalfWidth(char.codePointAt(0) ?? 0) ? HALF_WIDTH : 1) * fontPx;
    }
    lines += Math.max(1, Math.ceil(px / width));
  }
  return lines;
};
