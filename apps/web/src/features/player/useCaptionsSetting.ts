import { useState } from 'react';

const STORAGE_KEY = 'kagami.captions';

/** 字幕を表示するか。既定は表示で、切り替えたらこのブラウザに覚えておく */
export const useCaptionsSetting = () => {
  const [visible, setVisible] = useState(() => {
    try {
      return localStorage.getItem(STORAGE_KEY) !== 'off';
    } catch {
      return true;
    }
  });
  const update = (next: boolean) => {
    setVisible(next);
    try {
      localStorage.setItem(STORAGE_KEY, next ? 'on' : 'off');
    } catch {
      // 保存できなくても、このページの間は切り替わる
    }
  };
  return [visible, update] as const;
};
