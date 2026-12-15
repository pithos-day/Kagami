import { useMemo } from 'react';
import { parseShortcutOverrides, resolveBindings } from './shortcuts.ts';
import { createStoredStore } from './storedStore.ts';

/** キーボードのショートカットのうち、既定から変えた分（アカウントに保存して、どの端末でも同じキーにする） */
export const shortcutSetting = createStoredStore(
  'kagami.shortcuts',
  parseShortcutOverrides,
  JSON.stringify,
  { sync: true },
);

/** 操作ごとのいまのキー */
export const useShortcutBindings = () => {
  const overrides = shortcutSetting.use();
  return useMemo(() => resolveBindings(overrides), [overrides]);
};
