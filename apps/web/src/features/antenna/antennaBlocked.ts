import type { TunerUsage } from '../../api/kagami/tuner.ts';
import { t } from '../../i18n/index.ts';

/**
 * アンテナの受信状況を測れないときの理由。チューナーが全部ほかの録画や視聴に使われていれば、
 * Mirakurun は選局を待たせたまま失敗するので、測り始める前に断る
 */

/** チューナーの台数と空き（useTuners） */
type Tuners = { total: number; free: number; channels?: number[] };

/**
 * 判定に要るデータがまだなければ undefined（API に任せる）。
 * 同じチャンネルを受信しているならチューナーを分け合えるので測れる。
 * 空きがなくても、使っているのが録画でも視聴でもなければ（見終わったあとしばらく受信を続けているだけなど）、
 * transcoder が譲るので測れる
 */
export const antennaBlockedReason = ({
  tuners,
  usage,
  channelId,
  channelName,
}: {
  tuners: Tuners | undefined;
  usage: TunerUsage | undefined;
  channelId: number;
  channelName: (id: number) => string;
}): string | undefined => {
  if (!tuners || !usage || tuners.free > 0) return undefined;
  if (tuners.channels?.includes(channelId)) return undefined;
  const recording = usage.recordings.find((r) => r.channelId !== channelId);
  if (recording) {
    return t('antenna.blocked.recording', {
      channel: channelName(recording.channelId),
      name: recording.name,
    });
  }
  const viewer = usage.viewers.find((v) => v.channelId !== channelId);
  if (viewer) {
    return t('antenna.blocked.viewing', { channel: channelName(viewer.channelId) });
  }
  return undefined;
};
