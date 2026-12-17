import { useState } from 'react';
import { type FlagKey, settingDefaults } from './settingDefaults.ts';

/** on / off の設定のいまの値。保存した値がなければ（読めないときも）settingDefaults の値 */
export const readStoredFlag = (key: FlagKey): boolean => {
  try {
    const stored = localStorage.getItem(key);
    return stored === null ? settingDefaults[key] : stored === 'on';
  } catch {
    return settingDefaults[key];
  }
};

/** on / off の設定。切り替えたらこのブラウザに覚えておく（保存できなくても、そのページの間は効く）。既定は settingDefaults の値 */
export const useStoredFlag = (key: FlagKey) => {
  const [value, setValue] = useState(() => readStoredFlag(key));
  const update = (next: boolean) => {
    setValue(next);
    try {
      localStorage.setItem(key, next ? 'on' : 'off');
    } catch {
      // 保存できなくても、このページの間は切り替わる
    }
  };
  return [value, update] as const;
};
