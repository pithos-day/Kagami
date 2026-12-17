import type { TunerUsage } from '../../api/kagami/tuner.ts';
import { t } from '../../i18n/index.ts';
import { competingTypes, type TunerCounts, tunersFor } from '../../lib/tuners.ts';

/**
 * アンテナの受信状況を測れないときの理由。チューナーが全部ほかの録画や視聴に使われていれば、
 * Mirakurun は選局を待たせたまま失敗するので、測り始める前に断る
 */

/** チューナーの台数と空き（useTuners） */
type Tuners = TunerCounts & { channels?: number[] };

/**
 * 判定に要るデータがまだなければ undefined（API に任せる）。
 * 空きは、測るチャンネルの放送波を受信できるチューナーで数える（地上波が空いていても BS は測れない）。
 * 同じチャンネルを受信しているならチューナーを分け合えるので測れる。
 * 空きがなくても、使っているのが録画でも視聴でもなければ（見終わったあとしばらく受信を続けているだけなど）、
 * transcoder が譲るので測れる
 */
export const antennaBlockedReason = ({
  tuners,
  usage,
  channelId,
  channelName,
  channelType = () => undefined,
}: {
  tuners: Tuners | undefined;
  usage: TunerUsage | undefined;
  channelId: number;
  channelName: (id: number) => string;
  /** チャンネルの放送波（GR・BS・CS など）。分からなければ undefined で、全部のチューナーで数える */
  channelType?: (id: number) => string | undefined;
}): string | undefined => {
  if (!tuners || !usage) return undefined;
  const type = channelType(channelId);
  if (tunersFor(tuners, type).free > 0) return undefined;
  if (tuners.channels?.includes(channelId)) return undefined;
  // 理由に挙げるのは、同じチューナーを取り合う放送波のチャンネルだけ
  const competing = competingTypes(tuners, type);
  const competes = (id: number) => {
    const other = channelType(id);
    return (
      id !== channelId && (competing === undefined || other === undefined || competing.has(other))
    );
  };
  const recording = usage.recordings.find((r) => competes(r.channelId));
  if (recording) {
    return t('antenna.blocked.recording', {
      channel: channelName(recording.channelId),
      name: recording.name,
    });
  }
  const viewer = usage.viewers.find((v) => competes(v.channelId));
  if (viewer) {
    return t('antenna.blocked.viewing', { channel: channelName(viewer.channelId) });
  }
  return undefined;
};
