import type { ReceptionSample } from '../../api/kagami/liveThumbnails.ts';

/**
 * 受信状況をチャンネル（行）とチューナー（列）の表にする。
 * 行は channels の順で、1 回も測っていないチャンネルは出さない。列はチューナーの名前の順。
 * 測っていない組は undefined
 */
export const receptionTable = (
  samples: readonly ReceptionSample[],
  channels: readonly { id: number; name: string }[],
): {
  tuners: string[];
  rows: { channelId: number; name: string; cells: (ReceptionSample | undefined)[] }[];
} => {
  const tuners = [...new Set(samples.map((s) => s.tuner))].sort();
  const rows = channels.flatMap((channel) => {
    const own = samples.filter((s) => s.channelId === channel.id);
    if (own.length === 0) return [];
    return [
      {
        channelId: channel.id,
        name: channel.name,
        cells: tuners.map((tuner) => own.find((s) => s.tuner === tuner)),
      },
    ];
  });
  return { tuners, rows };
};
