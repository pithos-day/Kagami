/**
 * BML の文書が使うフォント（丸ゴシック・太丸ゴシック・角ゴシック）を登録する。
 *
 * フォントは apps/fontgen が作り、./fonts/ に置く（`pnpm fonts`。Docker のビルドでは毎回作る）。
 * BML は全角の空白で位置を揃えるので、等幅の Kosugi Maru（丸ゴシック）と Kosugi（角ゴシック）を使い、
 * 太丸ゴシックは Kosugi Maru を太らせたものを使う。
 * フォントは unicode-range ごとの woff2 に分かれているので、分割ごとに FontFace を登録する
 * （使った文字の分だけ読み込まれる）。
 * web-bml と同じく、太丸ゴシックは丸ゴシックの太字（font-weight: bold）としても登録する
 */
import { bmlBrowserFontNames } from 'web-bml';

/** apps/fontgen が出す対応表（fonts.json） */
type Manifest = Record<'maru' | 'boldMaru' | 'gothic', { file: string; unicodeRange: string }[]>;

// フォントを作っていなければ（./fonts/ がなければ）どちらも空になり、ブラウザのフォントで表示する
const manifests = import.meta.glob<Manifest>('./fonts/fonts.json', {
  import: 'default',
  eager: true,
});
const files = import.meta.glob<string>('./fonts/*.woff2', {
  query: '?url',
  import: 'default',
  eager: true,
});

/** 対応表のキーごとの、登録する名前と太さ */
const FACES: [keyof Manifest, string, string][] = [
  ['maru', bmlBrowserFontNames.roundGothic, 'normal'],
  ['boldMaru', bmlBrowserFontNames.boldRoundGothic, 'normal'],
  ['boldMaru', bmlBrowserFontNames.roundGothic, 'bold'],
  ['gothic', bmlBrowserFontNames.squareGothic, 'normal'],
];

let registered = false;

/** 一度だけ登録する。FontFace は使われるまで読み込まれない */
export const registerBmlFonts = () => {
  if (registered) return;
  registered = true;
  const manifest = Object.values(manifests)[0];
  if (!manifest) {
    console.warn('データ放送のフォントがありません。pnpm fonts で作ってください');
    return;
  }
  for (const [key, family, weight] of FACES) {
    for (const { file, unicodeRange } of manifest[key]) {
      const url = files[`./fonts/${file}`];
      if (!url) continue;
      document.fonts.add(
        new FontFace(family, `url(${url}) format('woff2')`, { unicodeRange, weight }),
      );
    }
  }
};
