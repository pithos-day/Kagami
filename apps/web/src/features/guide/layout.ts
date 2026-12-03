/** 番組表の縦方向の位置計算。描画から切り離してテストしやすくしておく */

export const PX_PER_MINUTE = 3;

const MINUTE_MS = 60 * 1000;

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

/** 表示範囲内の現在時刻の位置。範囲外なら null */
export const nowOffset = (now: number, windowStart: number, windowEnd: number): number | null =>
  now < windowStart || now >= windowEnd ? null : ((now - windowStart) / MINUTE_MS) * PX_PER_MINUTE;
