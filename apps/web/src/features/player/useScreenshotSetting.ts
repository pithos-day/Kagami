import { settingDefaults } from '../../lib/settingDefaults.ts';
import { useStoredFlag } from '../../lib/useStoredFlag.ts';

const KEY = 'kagami.screenshot.clipboard';

/** スクリーンショットを撮ったときに、クリップボードにもコピーするか */
export const useScreenshotClipboardSetting = () => useStoredFlag(KEY);

/** 押したときにいまの設定を読む（設定のページで変えた値を、開いているプレイヤーにも効かせる） */
export const screenshotClipboardEnabled = () => {
  try {
    const stored = localStorage.getItem(KEY);
    return stored === null ? settingDefaults[KEY] : stored === 'on';
  } catch {
    return settingDefaults[KEY];
  }
};
