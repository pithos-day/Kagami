/**
 * 画面と一緒に配る依存・フォントのライセンス表記（public/THIRD_PARTY_NOTICES.txt）を作る。
 *
 *   node scripts/generate-notices.ts          作る
 *   node scripts/generate-notices.ts --check  いまの依存と合っているかを確かめる（pnpm check と pre-commit）
 *
 * 実際にはバンドルされない推移的依存も含むが、表記の漏れを避けるため区別しない
 */
import { execFileSync } from 'node:child_process';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import {
  collectPackageNotices,
  type LicenseReport,
  type NoticeEntry,
  renderNotices,
} from './notices.ts';

const WEB = path.resolve(import.meta.dirname, '..');
const OUTPUT = path.join(WEB, 'public/THIRD_PARTY_NOTICES.txt');

/** devDependencies のうち、ビルドした CSS に中身が入るもの（index.css が @import する） */
const BUNDLED_DEV_DEPENDENCIES = new Set(['shadcn', 'tailwindcss', 'tw-animate-css']);

const readLicense = (file: string) =>
  readFileSync(path.join(import.meta.dirname, 'licenses', file), 'utf8');

/**
 * パッケージに全文が入っていない依存。バージョンが変わったら、上流で全文を確かめてからキーを変える
 * - react-remove-scroll-bar: https://github.com/theKashey/react-remove-scroll-bar/blob/master/LICENSE
 * - @nodable/entities: https://github.com/nodable/val-parsers/blob/main/LICENSE
 */
const FALLBACKS = {
  '@nodable/entities@3.1.0': readLicense('nodable-entities-MIT.txt'),
  'react-remove-scroll-bar@2.3.8': readLicense('react-remove-scroll-bar-MIT.txt'),
};

/** データ放送のフォント（apps/fontgen が作る）。全文は google/fonts の apache/kosugi/LICENSE.txt（Kosugi Maru も同じ） */
const googleFontsCommit = '99c71a05dd6b9e1224bd42d3ecef52ad91f72f65';
const FONTS: NoticeEntry[] = [
  {
    name: 'Kosugi',
    version: googleFontsCommit.slice(0, 8),
    license: 'Apache-2.0',
    homepage: 'https://github.com/googlefonts/kosugi',
    usage: 'Data broadcasting font. Modified: split into WOFF2 subsets.',
    licenseText: readLicense('kosugi-Apache-2.0.txt'),
    noticeText: 'Copyright 2010 The Kosugi Project Authors (https://github.com/googlefonts/kosugi)',
  },
  {
    name: 'Kosugi Maru',
    version: googleFontsCommit.slice(0, 8),
    license: 'Apache-2.0',
    homepage: 'https://github.com/googlefonts/kosugi-maru',
    usage:
      'Data broadcasting font. Modified: split into WOFF2 subsets, and emboldened to make a bold face.',
    licenseText: readLicense('kosugi-Apache-2.0.txt'),
    noticeText:
      'Copyright 2010 The Kosugi Maru Project Authors (https://github.com/googlefonts/kosugi-maru)',
  },
];

const readReport = (...args: string[]) =>
  JSON.parse(
    execFileSync('pnpm', ['licenses', 'list', '--json', ...args], { cwd: WEB, encoding: 'utf8' }),
  ) as LicenseReport;

const bundledDev = Object.fromEntries(
  Object.entries(readReport('--dev')).map(([license, packages]) => [
    license,
    packages.filter(({ name }) => BUNDLED_DEV_DEPENDENCIES.has(name)),
  ]),
);

const notices = renderNotices([
  ...collectPackageNotices(readReport('--prod'), FALLBACKS),
  ...collectPackageNotices(bundledDev),
  ...FONTS,
]);

if (!process.argv.includes('--check')) {
  writeFileSync(OUTPUT, notices);
} else if (!existsSync(OUTPUT) || readFileSync(OUTPUT, 'utf8') !== notices) {
  console.error(
    'THIRD_PARTY_NOTICES.txt が依存と合っていません。pnpm --filter @kagami/web notices で作り直してください',
  );
  process.exit(1);
}
