import { useSyncExternalStore } from 'react';

/** コメントの表示の設定。このブラウザに覚えておく */
export type CommentAppearance = {
  /** 不透明度（0.1〜1）。外観設定で変える */
  opacity: number;
  /** 文字の大きさの倍率（0.5〜2）。外観設定で変える */
  scale: number;
  /** コメントを映像からずらす秒数（-30〜30）。正なら遅らせ、負なら早める。プレイヤーの設定で変える */
  delay: number;
  /** 録画の再生バーの上に、コメントの勢いのグラフを出すか。外観設定で変える */
  heatmap: boolean;
};

const STORAGE_KEY = 'kagami.commentAppearance';
export const DEFAULT_COMMENT_APPEARANCE: CommentAppearance = {
  opacity: 0.7,
  scale: 1,
  delay: 0,
  heatmap: true,
};
export const COMMENT_DELAY_LIMIT = 30;

const clamp = (n: unknown, min: number, max: number, fallback: number) =>
  typeof n === 'number' && Number.isFinite(n) ? Math.min(max, Math.max(min, n)) : fallback;

/** ずらす秒数を範囲に収める。数でなければ 0 */
export const clampDelay = (n: unknown) =>
  clamp(n, -COMMENT_DELAY_LIMIT, COMMENT_DELAY_LIMIT, DEFAULT_COMMENT_APPEARANCE.delay);

/** 保存された値を読む。壊れていたり範囲外なら既定にする */
export const parseCommentAppearance = (stored: string | null): CommentAppearance => {
  let value: Partial<CommentAppearance> = {};
  try {
    value = stored ? (JSON.parse(stored) as Partial<CommentAppearance>) : {};
  } catch {
    // 既定を使う
  }
  return {
    opacity: clamp(value.opacity, 0.1, 1, DEFAULT_COMMENT_APPEARANCE.opacity),
    scale: clamp(value.scale, 0.5, 2, DEFAULT_COMMENT_APPEARANCE.scale),
    delay: clampDelay(value.delay),
    heatmap:
      typeof value.heatmap === 'boolean' ? value.heatmap : DEFAULT_COMMENT_APPEARANCE.heatmap,
  };
};

const read = () => {
  try {
    return parseCommentAppearance(localStorage.getItem(STORAGE_KEY));
  } catch {
    return DEFAULT_COMMENT_APPEARANCE;
  }
};

let current = read();
const listeners = new Set<() => void>();

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => listeners.delete(listener);
};

/** いまの設定（描画のループから読む） */
export const getCommentAppearance = () => current;

export const setCommentAppearance = (next: Partial<CommentAppearance>) => {
  current = { ...current, ...next };
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(current));
  } catch {
    // 保存できなくても、このページの間は効く
  }
  for (const l of listeners) l();
};

export const useCommentAppearance = () =>
  useSyncExternalStore(subscribe, getCommentAppearance, getCommentAppearance);
