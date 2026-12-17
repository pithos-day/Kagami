/**
 * 予約がチューナーの数を超えるかの判定。EPGStation は手動の予約が競合すると 500 を返すので、送る前にここで止める。
 * 同じ物理チャンネルのサービスは 1 本のチューナーで録れる（Mirakurun が共有する）。
 * チューナーは放送波ごとに数える（地上波のチューナーが余っていても、BS の録画には使えない）
 */

import { competingTypes, type TunerCounts, tunersFit } from './tuners.ts';

type Span = { startAt: number; endAt: number; channelId: number };

type Reserve = Span & { name: string; isSkip: boolean; isConflict: boolean; isOverlap: boolean };

/** チャンネルの物理チャンネル（同じなら 1 本で録れる）と放送波（GR・BS・CS など） */
type ChannelTuning = { physical: string; type: string };

/**
 * program を足すとチューナーが足りなくなる時刻があれば、その時刻に同じチューナーを取り合う予約を返す。足りるなら空
 * @param tuning チャンネル ID から物理チャンネルと放送波（分からなければ undefined で、どのチューナーも使う別のチャンネルとして数える）
 */
export const conflictingReserves = <R extends Reserve>(
  program: Span,
  reserves: readonly R[],
  tuning: (channelId: number) => ChannelTuning | undefined,
  tuners: TunerCounts,
): R[] => {
  const key = (channelId: number) => tuning(channelId)?.physical ?? `id:${channelId}`;
  // program とチューナーを取り合う放送波（BS と CS は同じチューナーを使うことがある）。分からなければ全部
  const competing = competingTypes(tuners, tuning(program.channelId)?.type);
  const competes = (channelId: number) => {
    const type = tuning(channelId)?.type;
    return competing === undefined || type === undefined || competing.has(type);
  };
  // 実際に録画される予約だけ（除外・競合・重複は録画されない）
  const active = reserves.filter(
    (r) =>
      !r.isSkip &&
      !r.isConflict &&
      !r.isOverlap &&
      r.startAt < program.endAt &&
      r.endAt > program.startAt &&
      competes(r.channelId),
  );
  // 使うチューナーの数が増えるのは、だれかが始まる時刻だけ
  const points = [
    program.startAt,
    ...active.map((r) => r.startAt).filter((t) => t > program.startAt),
  ];
  for (const t of points) {
    const recording = active.filter((r) => r.startAt <= t && t < r.endAt);
    // 物理チャンネルごとに 1 本。それぞれの放送波を受信できるチューナーに割り当てられるか
    const channels = new Map<string, string | undefined>();
    for (const id of [program.channelId, ...recording.map((r) => r.channelId)]) {
      channels.set(key(id), tuning(id)?.type);
    }
    if (!tunersFit(tuners, [...channels.values()])) {
      return recording.filter((r) => key(r.channelId) !== key(program.channelId));
    }
  }
  return [];
};
