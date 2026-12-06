import { MINUTE_MS } from '../../lib/time.ts';

/** 番組表の縦方向の位置計算。描画から切り離してテストしやすくしておく */

export const PX_PER_MINUTE = 3;

export type Block = { top: number; height: number };

/**
 * 表示範囲 [windowStart, windowEnd) に収まるように番組を切り詰めて、上端と高さを返す。
 * 範囲と重ならない番組は null。
 */
export const programBlock = (
  program: { startAt: number; endAt: number },
  windowStart: number,
  windowEnd: number,
): Block | null => {
  const start = Math.max(program.startAt, windowStart);
  const end = Math.min(program.endAt, windowEnd);
  if (end <= start) return null;

  return {
    top: ((start - windowStart) / MINUTE_MS) * PX_PER_MINUTE,
    height: ((end - start) / MINUTE_MS) * PX_PER_MINUTE,
  };
};

/** 表の始まりから time までの高さ（px） */
export const timeOffset = (time: number, rangeStart: number): number =>
  ((time - rangeStart) / MINUTE_MS) * PX_PER_MINUTE;

/** 表の上端から px の位置の時刻 */
export const timeAt = (px: number, rangeStart: number): number =>
  rangeStart + (px / PX_PER_MINUTE) * MINUTE_MS;
