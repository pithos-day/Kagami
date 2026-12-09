import { parseCmEffect } from '../../lib/cmEffect.ts';
import { createStoredFlag, createStoredStore } from '../../lib/storedStore.ts';

/** 録画で放送当時の時刻を右上に出すか。既定は出さない */
export const clockSetting = createStoredFlag('kagami.player.clock', false, { sync: true });

/** ライブで、放送中の番組の開始より前（巻き戻せる前の番組）を再生バーとコメントリストに出すか。既定は出す */
export const beforeProgramSetting = createStoredFlag('kagami.player.beforeProgram', true, {
  sync: true,
});

/** 録画で、番組の途中から録った・途中で止まったときに、録っていない部分まで再生バーを伸ばすか。既定は出す */
export const unrecordedSetting = createStoredFlag('kagami.player.unrecorded', true, { sync: true });

/** CM の区間を再生している間の音量と明るさ（試験的な機能）。既定はどちらも 100 % */
export const cmEffectSetting = createStoredStore(
  'kagami.player.cmEffect',
  parseCmEffect,
  JSON.stringify,
  { sync: true },
);

/** スクリーンショットに重ねるもの。どれもプレイヤーで表示しているときだけ重ねる */
export type ScreenshotOverlay = { captions: boolean; comments: boolean; clock: boolean };

export const DEFAULT_SCREENSHOT_OVERLAY: ScreenshotOverlay = {
  captions: true,
  comments: true,
  clock: true,
};

/** 保存された値を読む。壊れていたり欠けていたりすれば、その項目は既定にする */
export const parseScreenshotOverlay = (stored: string | null): ScreenshotOverlay => {
  let value: Partial<Record<keyof ScreenshotOverlay, unknown>> = {};
  try {
    const parsed: unknown = stored ? JSON.parse(stored) : {};
    if (parsed && typeof parsed === 'object') value = parsed;
  } catch {
    // 既定を使う
  }
  const flag = (key: keyof ScreenshotOverlay) => {
    const v = value[key];
    return typeof v === 'boolean' ? v : DEFAULT_SCREENSHOT_OVERLAY[key];
  };
  return { captions: flag('captions'), comments: flag('comments'), clock: flag('clock') };
};

export const screenshotOverlaySetting = createStoredStore(
  'kagami.screenshot.overlay',
  parseScreenshotOverlay,
  JSON.stringify,
  { sync: true },
);

/** 再生速度の範囲と、メニューに並べる速度（YouTube と同じく 0.25〜3 倍） */
export const MIN_RATE = 0.25;
export const MAX_RATE = 3;
export const RATE_STEP = 0.05;
export const RATE_PRESETS = [0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3] as const;

/** 範囲に収め、スライダーの刻み（0.05）にそろえる */
export const clampRate = (rate: number) => {
  if (!Number.isFinite(rate)) return 1;
  const stepped = Math.round(rate / RATE_STEP) * RATE_STEP;
  return Math.min(MAX_RATE, Math.max(MIN_RATE, Number(stepped.toFixed(2))));
};

/** 速度の表示（1.5 → "1.5"、1.25 → "1.25"） */
export const formatRate = (rate: number) => String(Number(rate.toFixed(2)));
