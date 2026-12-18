import { clamp, clamp01 } from './clamp.ts';

/** 録画の合計が上限のこの割合を超えたら、ゲージの色が変わる */
export const STORAGE_HIGH_RATIO = 0.9;

type GaugeInput = {
  /** 録画の合計（byte） */
  used: number;
  /** 録画の上限（byte）。0 は上限なし */
  limit: number;
  /** ディスクの空き（byte）。まだ取れていなければ undefined */
  available: number | undefined;
};

type Gauge = {
  /** 使った分の割合（0〜1。左から塗る） */
  used: number;
  /** ディスクの空きが足りず、上限まで録画できない分の割合（0〜1。右から塗る） */
  unreachable: number;
};

/**
 * 録画の容量のゲージの区切り。上限がなければ undefined。
 * 上限までの残りよりディスクの空きが少ないとき、足りない分を unreachable で返す
 */
export const storageGauge = ({ used, limit, available }: GaugeInput): Gauge | undefined => {
  if (limit <= 0) return undefined;
  const usedRatio = clamp01(used / limit);
  // 空きが分からないあいだは、足りない分を出さない
  const lacking = available === undefined ? 0 : limit - used - Math.max(available, 0);
  return {
    used: usedRatio,
    unreachable: clamp(lacking / limit, 0, 1 - usedRatio),
  };
};
