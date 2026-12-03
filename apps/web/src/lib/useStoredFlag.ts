import { useState } from 'react';

/** on / off の設定。切り替えたらこのブラウザに覚えておく（保存できなくても、そのページの間は効く） */
export const useStoredFlag = (key: string, initial: boolean) => {
  const [value, setValue] = useState(() => {
    try {
      const stored = localStorage.getItem(key);
      return stored === null ? initial : stored === 'on';
    } catch {
      return initial;
    }
  });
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
