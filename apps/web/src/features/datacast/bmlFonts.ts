/**
 * BML の文書が使うフォント（丸ゴシック・太丸ゴシック・角ゴシック）を登録する。
 *
 * BML は全角の空白で位置を揃えるので、仕様どおり等幅の Kosugi Maru（丸ゴシック）と Kosugi（角ゴシック）を使う。
 * fontsource の woff2 は unicode-range ごとに分かれているので、それぞれを BML の名前で登録し直す
 * （使った文字の分だけ読み込まれる）。
 *
 * TODO: 太丸ゴシックは Kosugi Maru を太らせたものを自前で作るまで、丸ゴシックと同じものを使う
 */
import gothicRanges from '@fontsource/kosugi/unicode.json';
import maruRanges from '@fontsource/kosugi-maru/unicode.json';
import { bmlBrowserFontNames } from 'web-bml';

const maruFiles = import.meta.glob<string>(
  '/node_modules/@fontsource/kosugi-maru/files/kosugi-maru-*-400-normal.woff2',
  { query: '?url', import: 'default', eager: true },
);
const gothicFiles = import.meta.glob<string>(
  '/node_modules/@fontsource/kosugi/files/kosugi-*-400-normal.woff2',
  { query: '?url', import: 'default', eager: true },
);

/** unicode.json のキー（"[12]"）と woff2 の URL から、分割ごとの FontFace を作る */
const faces = (
  family: string,
  ranges: Record<string, string>,
  files: Record<string, string>,
  prefix: string,
) =>
  Object.entries(ranges).flatMap(([key, unicodeRange]) => {
    const subset = key.replace(/^\[|\]$/g, '');
    const url = Object.entries(files).find(([path]) =>
      path.endsWith(`/${prefix}-${subset}-400-normal.woff2`),
    )?.[1];
    return url ? [new FontFace(family, `url(${url}) format('woff2')`, { unicodeRange })] : [];
  });

let registered = false;

/** 一度だけ登録する。FontFace は使われるまで読み込まれない */
export const registerBmlFonts = () => {
  if (registered) return;
  registered = true;
  for (const face of [
    ...faces(bmlBrowserFontNames.roundGothic, maruRanges, maruFiles, 'kosugi-maru'),
    ...faces(bmlBrowserFontNames.boldRoundGothic, maruRanges, maruFiles, 'kosugi-maru'),
    ...faces(bmlBrowserFontNames.squareGothic, gothicRanges, gothicFiles, 'kosugi'),
  ]) {
    document.fonts.add(face);
  }
};
