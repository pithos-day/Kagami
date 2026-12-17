import { clamp } from './clamp.ts';
import { settingDefaults } from './settingDefaults.ts';
import type { Span } from './span.ts';

/**
 * CM の区間を再生している間の音量と映像の明るさ（0〜100 %）。
 * 再生バーに黄色で出している CM の区間に入ったら下げ、出たら戻す
 */
export type CmEffect = { volume: number; brightness: number };

const percentOr = (value: unknown, fallback: number) =>
  typeof value === 'number' && Number.isFinite(value) ? clamp(Math.round(value), 0, 100) : fallback;

/** 保存された値を読む。壊れていたり欠けていたりすれば、その項目は既定にする */
export const parseCmEffect = (stored: string | null): CmEffect => {
  let value: Record<string, unknown> = {};
  try {
    const parsed: unknown = stored ? JSON.parse(stored) : {};
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed))
      value = parsed as Record<string, unknown>;
  } catch {
    // 既定を使う
  }
  const fallback = settingDefaults['kagami.player.cmEffect'];
  return {
    volume: percentOr(value.volume, fallback.volume),
    brightness: percentOr(value.brightness, fallback.brightness),
  };
};

/** at（再生バーの CM の区間と同じ単位）が CM の区間に入っているか。終わりちょうどは CM の外 */
export const isInCm = (cm: readonly Span[] | undefined, at: number | undefined) =>
  at !== undefined && (cm?.some((r) => r.from <= at && at < r.to) ?? false);

/** いまの再生位置で映像と音に掛ける倍率（0〜1）。CM の外なら 1 */
export const cmFactors = (effect: CmEffect, inCm: boolean) =>
  inCm
    ? { volume: effect.volume / 100, brightness: effect.brightness / 100 }
    : { volume: 1, brightness: 1 };

/**
 * CM の間だけ音量に倍率を掛ける。ユーザーが選んだ音量（base）は別に持ち、音量のスライダーには base を出して、
 * 動かしたら base を変える（CM の間に動かしても、CM が終われば動かした音量になる）
 */
export class ScaledVolume {
  private readonly element: { volume: number };
  private base: number;
  private factor = 1;

  constructor(element: { volume: number }) {
    this.element = element;
    this.base = element.volume;
  }

  /** 倍率を変える。倍率が 1 の間は、要素の音量をそのまま base とみなす（ほかで変えた音量を拾う） */
  setFactor(factor: number) {
    if (this.factor === 1) this.base = this.element.volume;
    if (factor === this.factor) return;
    this.factor = factor;
    this.element.volume = this.base * factor;
  }

  /** ユーザーが選んだ音量 */
  get userVolume() {
    return this.factor === 1 ? this.element.volume : this.base;
  }

  /** ユーザーが音量を選んだ */
  setUserVolume(volume: number) {
    this.base = volume;
    this.element.volume = volume * this.factor;
  }
}

/** CM の終わりまでこれより短ければ、スキップしない（秒。プレイヤーの「CM をスキップ」・自動スキップ・リモコンで共通） */
export const CM_SKIP_MIN_REMAINING_SEC = 2;

/**
 * いまの位置 at が入っている CM の区間の終わり（スキップの行き先）。単位は再生バーの CM の区間と同じ。
 * - 終わりまで minRemaining より短ければ出さない（飛んだ先が少し手前に着いても、もう一度出さない）
 * - 終わりが reachableEnd（再生できるいちばん先。ライブで受信していない先など）より先なら飛べないので出さない
 */
export const cmSkipTarget = (
  cm: readonly Span[] | undefined,
  at: number | undefined,
  { minRemaining, reachableEnd }: { minRemaining: number; reachableEnd?: number },
): number | undefined => {
  if (at === undefined) return undefined;
  const span = cm?.find((r) => r.from <= at && at < r.to);
  if (!span || span.to - at < minRemaining) return undefined;
  if (reachableEnd !== undefined && span.to > reachableEnd) return undefined;
  return span.to;
};

/**
 * CM の自動スキップで、飛ぶかを決める。行き先 target（cmSkipTarget）があれば飛ぶが、同じ CM（終わりが同じ）は 1 回だけ。
 * 飛ばしたあとに自分で CM へ戻ったときは、見たいのだと考えて飛ばさない
 */
export const createCmAutoSkip = () => {
  const skipped = new Set<number>();
  return (target: number | undefined): number | undefined => {
    if (target === undefined || skipped.has(target)) return undefined;
    skipped.add(target);
    return target;
  };
};
