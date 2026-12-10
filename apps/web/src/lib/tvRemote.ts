import { t } from '../i18n/index.ts';

/** スマホからの TV の操作を、送る前に判定する（server も同じ条件で断る） */

type TvLike = { connected: boolean; power: boolean };

/** TV を操作できない理由。操作できれば undefined */
export const remoteUnavailableReason = (tv: TvLike) =>
  tv.connected ? undefined : t('tv.remote.offline');

/** 電源のボタンを押せない理由。つながっていない TV も、オンなら消せる（server も消すことだけは受け付ける） */
export const powerUnavailableReason = (tv: TvLike) =>
  tv.power ? undefined : remoteUnavailableReason(tv);

/**
 * チャンネルを選んだときに送る操作。オフなら電源も入れる（チャンネルだけを送ると server は断る）
 */
export const channelControl = (tv: TvLike, channelId: number) =>
  tv.power ? { channelId } : { power: true, channelId };

/** 再生に失敗したら、この間隔（ミリ秒）で開き直す。続けて失敗するほど長く待つ */
export const retryDelay = (failures: number) =>
  Math.min(5000 * 2 ** Math.max(0, failures - 1), 60 * 1000);
