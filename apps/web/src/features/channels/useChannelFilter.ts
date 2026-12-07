import { useMemo } from 'react';
import { useChannels } from '../../api/epgstation/queries.ts';
import { mainChannelIds } from '../../lib/channels.ts';
import { createStoredFlag } from '../../lib/storedStore.ts';

/** サブチャンネルを出すか。アカウントにも保存する */
const showSubSetting = createStoredFlag('kagami.showSubChannels', false, { sync: true });

/**
 * サブチャンネル（札幌テレビ2 など）を出すかどうか。既定は出さない。
 * 番組表・視聴ページ・トップページで同じ設定を使う
 */
export const useChannelFilter = () => {
  const channels = useChannels();
  const showSub = showSubSetting.use();
  const setShowSub = showSubSetting.set;
  const mainIds = useMemo(
    () => (channels.data ? mainChannelIds(channels.data) : undefined),
    [channels.data],
  );
  const isMain = (channelId: number) => !mainIds || mainIds.has(channelId);
  const isShown = (channelId: number) => showSub || isMain(channelId);
  return { showSub, setShowSub, isShown, isMain };
};
