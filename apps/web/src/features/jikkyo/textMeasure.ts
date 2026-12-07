import { clearCache, layout, type PreparedText, prepare } from '@chenglou/pretext';
import { commentRowHeight, LINE_PX } from './commentList.ts';

/**
 * コメントリストの行の高さを、DOM に描かずに求める。
 * 測る前の行の位置を決めるのに使う。外れると、描いて測ったときに高さの合計が変わり、
 * スクロールバーのつまみがカーソルからずれる。
 * 文字の幅は canvas でフォントから測る（pretext）。同じ本文は一度だけ測る
 */

let preparedFont = '';
const prepared = new Map<string, PreparedText>();

/** フォントを読み込んだら、それまでに測った文字の幅（代わりのフォントで測ったもの）を捨てる */
export const resetTextMeasure = () => {
  clearCache();
  prepared.clear();
};

/** 本文 text をフォント font、幅 width（px）で折り返したときの行の高さ（px） */
export const measureCommentRowHeight = (text: string, font: string, width: number) => {
  if (font !== preparedFont) {
    prepared.clear();
    preparedFont = font;
  }
  let p = prepared.get(text);
  if (!p) {
    // 行の本文は whitespace-pre-wrap と break-words（overflow-wrap: break-word）で描く
    p = prepare(text, font, { whiteSpace: 'pre-wrap' });
    prepared.set(text, p);
  }
  return commentRowHeight(layout(p, width, LINE_PX).lineCount);
};

/** フォントの読み込みを頼んだ文字 */
const requestedChars = new Set<string>();
const scanned = new WeakSet<object>();

/**
 * comments の本文に使う文字のフォントを読み込む（フォントは文字の範囲ごとに分かれていて、
 * 描くまで読み込まれない）。新しく読み込んだものがあれば true で終わる
 */
export const loadCommentFonts = async (
  comments: readonly { text: string }[],
  font: string,
): Promise<boolean> => {
  const chars = new Set<string>();
  for (const c of comments) {
    if (scanned.has(c)) continue;
    scanned.add(c);
    for (const char of c.text) if (!requestedChars.has(char)) chars.add(char);
  }
  if (chars.size === 0) return false;
  for (const char of chars) requestedChars.add(char);
  const faces = await document.fonts.load(font, [...chars].join(''));
  return faces.length > 0;
};
