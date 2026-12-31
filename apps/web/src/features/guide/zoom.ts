import { clamp } from '../../lib/clamp.ts';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import { createStoredStore } from '../../lib/storedStore.ts';

/** 番組表の縦幅（1 分あたりの高さ）を、ピンチや Ctrl+ホイールで変えるための計算 */

/** 1 分あたりの高さの下限と上限（px）。下限は 30 分の番組に 2 行ほど入る高さ */
export const MIN_PX_PER_MINUTE = 1;
export const MAX_PX_PER_MINUTE = 10;

export const clampPxPerMinute = (value: number): number =>
  clamp(value, MIN_PX_PER_MINUTE, MAX_PX_PER_MINUTE);

/** 1 回の wheel で動かす量の上限（px）。マウスのホイール 1 段（100 px ほど）で縦幅が 3 割ほど変わる */
const WHEEL_DELTA_LIMIT = 25;
const LINE_PX = 16;
const PAGE_PX = 400;

/**
 * Ctrl+ホイール（トラックパッドのピンチも、ブラウザがこの形で送ってくる）の deltaY から倍率を出す。
 * 上に回す・指を広げる（deltaY が負）と縦幅が広がる。
 * Chrome はピンチの倍率 s を deltaY = -100 log(s) にして送るので、小さな動きはその倍率どおりにする
 */
export const wheelZoomFactor = (deltaY: number, deltaMode: number): number => {
  const px = deltaMode === 1 ? deltaY * LINE_PX : deltaMode === 2 ? deltaY * PAGE_PX : deltaY;
  const limited = clamp(px, -WHEEL_DELTA_LIMIT, WHEEL_DELTA_LIMIT);
  return Math.exp(-limited / 100);
};

/**
 * 縦幅を from から to に変えたあとのスクロール位置。
 * 指（ポインター）の位置 anchorY（スクロール領域の上端から）にある時刻が、変える前と同じ高さに残るようにする。
 * header は表の上に貼り付いている局名の行の高さ
 */
export const zoomedScrollTop = ({
  scrollTop,
  anchorY,
  header,
  from,
  to,
}: {
  scrollTop: number;
  anchorY: number;
  header: number;
  from: number;
  to: number;
}): number => {
  const offset = Math.max(0, anchorY - header);
  const content = scrollTop + offset;
  return Math.max(0, (content * to) / from - offset);
};

/** 保存された縦幅を読む。壊れていれば既定にする */
export const parsePxPerMinute = (stored: string | null): number => {
  const value = stored === null ? Number.NaN : Number(stored);
  return Number.isFinite(value)
    ? clampPxPerMinute(value)
    : settingDefaults['kagami.guide.pxPerMinute'];
};

/**
 * 番組表の縦幅。画面の大きさで合う値が違うので、アカウントには保存せず、このブラウザにだけ覚える
 */
export const guideZoomSetting = createStoredStore(
  'kagami.guide.pxPerMinute',
  parsePxPerMinute,
  (value) => String(Math.round(value * 100) / 100),
);
