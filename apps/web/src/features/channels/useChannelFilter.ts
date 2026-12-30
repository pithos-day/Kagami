import { useMemo } from 'react';
import { useChannels } from '../../api/epgstation/queries.ts';
import { mainChannelIds, parseHiddenChannels, withHidden } from '../../lib/channels.ts';
import { createStoredFlag, createStoredStore } from '../../lib/storedStore.ts';

/** サブチャンネルを出すか。アカウントにも保存する */
const showSubSetting = createStoredFlag('kagami.showSubChannels', { sync: true });

/** 出さないチャンネルの ID。アカウントにも保存する */
const hiddenSetting = createStoredStore(
  'kagami.hiddenChannels',
  parseHiddenChannels,
  JSON.stringify,
  { sync: true },
);

/** チャンネルをまとめて出す・出さないに変える */
export const setChannelsHidden = (ids: readonly number[], hide: boolean) =>
  hiddenSetting.set(withHidden(hiddenSetting.get(), ids, hide));

/**
 * チャンネルを出すかどうか。サブチャンネル（札幌テレビ2 など）と、設定で隠したチャンネルを除く。
 * 番組表・視聴ページ・トップページで同じ設定を使う
 */
export const useChannelFilter = () => {
  const channels = useChannels();
  const showSub = showSubSetting.use();
  const setShowSub = showSubSetting.set;
  const hidden = hiddenSetting.use();
  const mainIds = useMemo(
    () => (channels.data ? mainChannelIds(channels.data) : undefined),
    [channels.data],
  );
  const hiddenIds = useMemo(() => new Set(hidden), [hidden]);
  const isMain = (channelId: number) => !mainIds || mainIds.has(channelId);
  const isHidden = (channelId: number) => hiddenIds.has(channelId);
  const isShown = (channelId: number) => !isHidden(channelId) && (showSub || isMain(channelId));
  return { showSub, setShowSub, isShown, isMain, isHidden };
};
