import { settingDefaults } from '../../lib/settingDefaults.ts';
import { createStoredStore } from '../../lib/storedStore.ts';

/** コメントの表示の設定。アカウントにも保存する */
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

const STORAGE_KEY = 'kagami.commentAppearance' as const;
const DEFAULT_COMMENT_APPEARANCE = settingDefaults[STORAGE_KEY];

const flag = (v: unknown, fallback: boolean) => (typeof v === 'boolean' ? v : fallback);

/** n が数ならば min〜max に収め、数でなければ fallback にする（保存された値を読むとき） */
const numberInRangeOr = (n: unknown, min: number, max: number, fallback: number) =>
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
    opacity: numberInRangeOr(value.opacity, 0.1, 1, DEFAULT_COMMENT_APPEARANCE.opacity),
    scale: numberInRangeOr(value.scale, 0.5, 2, DEFAULT_COMMENT_APPEARANCE.scale),
    heatmap: flag(value.heatmap, DEFAULT_COMMENT_APPEARANCE.heatmap),
    colors: flag(value.colors, DEFAULT_COMMENT_APPEARANCE.colors),
    sizes: flag(value.sizes, DEFAULT_COMMENT_APPEARANCE.sizes),
    positions: flag(value.positions, DEFAULT_COMMENT_APPEARANCE.positions),
  };
};

/** コメントの見た目の設定。アカウントにも保存し、このブラウザにも残す */
export const commentAppearanceSetting = createStoredStore(
  STORAGE_KEY,
  parseCommentAppearance,
  JSON.stringify,
  {
    sync: true,
  },
);

/** いまの設定（描画のループから読む） */
export const getCommentAppearance = commentAppearanceSetting.get;

export const setCommentAppearance = (next: Partial<CommentAppearance>) =>
  commentAppearanceSetting.set({ ...commentAppearanceSetting.get(), ...next });

export const useCommentAppearance = commentAppearanceSetting.use;
