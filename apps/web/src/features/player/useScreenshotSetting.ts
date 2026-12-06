import { useStoredFlag } from '../../lib/useStoredFlag.ts';

const KEY = 'kagami.screenshot.clipboard';

/** スクリーンショットを撮ったときに、クリップボードにもコピーするか。既定はしない */
export const useScreenshotClipboardSetting = () => useStoredFlag(KEY, false);

/** 押したときにいまの設定を読む（設定のページで変えた値を、開いているプレイヤーにも効かせる） */
export const screenshotClipboardEnabled = () => {
  try {
    return localStorage.getItem(KEY) === 'on';
  } catch {
    return false;
  }
};
