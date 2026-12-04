/**
 * 多言語対応の入り口。いまは日本語だけで、文言は ja.ts にキーで置く。
 * 言語を増やすときは辞書を足し、ここで選ぶ。
 */
import { ja, type MessageKey } from './ja.ts';

export type { MessageKey };

type Params = Record<string, string | number>;

/** 文言の {name} を params の値で置き換える */
export const format = (message: string, params?: Params) =>
  params === undefined
    ? message
    : message.replace(/\{(\w+)\}/g, (match, name: string) =>
        name in params ? String(params[name]) : match,
      );

/** キーに対応する文言を返す */
export const t = (key: MessageKey, params?: Params) => format(ja[key], params);
