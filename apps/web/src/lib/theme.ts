import { useState } from 'react';

export type ThemeSetting = 'system' | 'light' | 'dark';

/** index.html の先頭のスクリプトも同じキーを読む */
const STORAGE_KEY = 'kagami.theme';
const DARK_QUERY = '(prefers-color-scheme: dark)';

const readSetting = (): ThemeSetting => {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    return stored === 'light' || stored === 'dark' ? stored : 'system';
  } catch {
    return 'system';
  }
};

/** 設定と OS の設定から、実際に使うテーマを決める */
export const resolveTheme = (setting: ThemeSetting, systemDark: boolean) =>
  setting === 'system' ? (systemDark ? 'dark' : 'light') : setting;

// 保存できないブラウザでも、ページを開いている間は選んだテーマを使う
let current: ThemeSetting = 'system';

const apply = () => {
  document.documentElement.dataset.theme = resolveTheme(current, matchMedia(DARK_QUERY).matches);
};

/** 起動時に一度呼ぶ。「システムに合わせる」の間は、OS の設定が変わったら追いかける */
export const initTheme = () => {
  current = readSetting();
  apply();
  matchMedia(DARK_QUERY).addEventListener('change', apply);
};

/** テーマの設定。このブラウザに覚えておく */
export const useThemeSetting = () => {
  const [setting, setSetting] = useState(() => current);
  const update = (next: ThemeSetting) => {
    current = next;
    apply();
    setSetting(next);
    try {
      if (next === 'system') localStorage.removeItem(STORAGE_KEY);
      else localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // 保存できなくても、このページの間は切り替わる
    }
  };
  return [setting, update] as const;
};
