import { useSyncExternalStore } from 'react';

/** コメントの表示の設定。このブラウザに覚えておく */
export type CommentAppearance = {
  /** 不透明度（0.1〜1）。外観設定で変える */
  opacity: number;
  /** 文字の大きさの倍率（0.5〜2）。外観設定で変える */
  scale: number;
  /** 録画の再生バーの上に、コメントの勢いのグラフを出すか。外観設定で変える */
  heatmap: boolean;
  /** コメントに指定された色で出すか。オフならすべて白で出す */
  colors: boolean;
  /** コメントに指定された大きさ（大・小）で出すか。オフならすべて標準の大きさで出す */
  sizes: boolean;
  /** コメントに指定された位置（上・下に固定）で出すか。オフならすべて流す */
  positions: boolean;
};

const STORAGE_KEY = 'kagami.commentAppearance';
export const DEFAULT_COMMENT_APPEARANCE: CommentAppearance = {
  opacity: 0.7,
  scale: 1,
  heatmap: true,
  colors: true,
  sizes: true,
  positions: true,
};

const flag = (v: unknown, fallback: boolean) => (typeof v === 'boolean' ? v : fallback);

const clamp = (n: unknown, min: number, max: number, fallback: number) =>
  typeof n === 'number' && Number.isFinite(n) ? Math.min(max, Math.max(min, n)) : fallback;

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
    heatmap: flag(value.heatmap, DEFAULT_COMMENT_APPEARANCE.heatmap),
    colors: flag(value.colors, DEFAULT_COMMENT_APPEARANCE.colors),
    sizes: flag(value.sizes, DEFAULT_COMMENT_APPEARANCE.sizes),
    positions: flag(value.positions, DEFAULT_COMMENT_APPEARANCE.positions),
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
