import { settingDefaults } from './settingDefaults.ts';
import { createStoredStore } from './storedStore.ts';

export type ThemeSetting = 'system' | 'light' | 'dark';

const DARK_QUERY = '(prefers-color-scheme: dark)';

/** 設定と OS の設定から、実際に使うテーマを決める */
export const resolveTheme = (setting: ThemeSetting, systemDark: boolean) => {
  if (setting !== 'system') return setting;
  return systemDark ? 'dark' : 'light';
};

/**
 * テーマの設定。アカウントにも保存し、このブラウザにも残す。
 * index.html の先頭のスクリプトも同じキー（kagami.theme）を読み、描画の前に付ける（ちらつかないように）
 */
const themeSetting = createStoredStore<ThemeSetting>(
  'kagami.theme',
  (stored) =>
    stored === 'system' || stored === 'light' || stored === 'dark'
      ? stored
      : settingDefaults['kagami.theme'],
  (value) => value,
  { sync: true },
);

const apply = () => {
  document.documentElement.dataset.theme = resolveTheme(
    themeSetting.get(),
    matchMedia(DARK_QUERY).matches,
  );
};

/** 起動時に一度呼ぶ。設定が変わったとき（ほかの端末で変えた値を読んだときも）と、「システムに合わせる」の間に OS の設定が変わったときに付け直す */
export const initTheme = () => {
  apply();
  themeSetting.subscribe(apply);
  matchMedia(DARK_QUERY).addEventListener('change', apply);
};

export const useThemeSetting = () => [themeSetting.use(), themeSetting.set] as const;
