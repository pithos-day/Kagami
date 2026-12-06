import type { TunerUsage } from '../../api/kagami/tuner.ts';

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
    return `${channelName(recording.channelId)}で「${recording.name}」を録画中なので、チューナーが空いていません。録画が終わってから測ってください。`;
  }
  const viewer = usage.viewers.find((v) => v.channelId !== channelId);
  if (viewer) {
    return `${channelName(viewer.channelId)}を視聴中の人がいるので、チューナーが空いていません。視聴が終わってから測ってください。`;
  }
  return undefined;
};
