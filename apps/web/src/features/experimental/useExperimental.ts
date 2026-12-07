import { useExperimentalSettings } from '../../api/kagami/experimental.ts';
import { isExperimentalShown } from '../../lib/experimental.ts';
import { createStoredFlag } from '../../lib/storedStore.ts';

/** 試験的な機能を表示するか（ユーザーごと）。アカウントにも保存する。既定は出さない */
export const showExperimentalSetting = createStoredFlag('kagami.experimental.show', false, {
  sync: true,
});

/**
 * 試験的な機能を画面に出すか。管理者がアプリ全体で有効にし、ユーザーが表示すると選んだときだけ true。
 * 試験的な機能の UI はこれで出し分ける（server の処理は server でもアプリの設定を見て断る）
 * @public まだ使う機能がないので、knip に未使用と言われないようにしておく
 */
export const useExperimental = () => {
  const settings = useExperimentalSettings();
  return isExperimentalShown(settings.data?.enabled, showExperimentalSetting.use());
};
