/**
 * 予約がチューナーの数を超えるかの判定。EPGStation は手動の予約が競合すると 500 を返すので、送る前にここで止める。
 * 同じ物理チャンネルのサービスは 1 本のチューナーで録れる（Mirakurun が共有する）
 */

type Span = { startAt: number; endAt: number; channelId: number };

type Reserve = Span & { name: string; isSkip: boolean; isConflict: boolean; isOverlap: boolean };

/**
 * program を足すとチューナーが足りなくなる時刻があれば、その時刻に録画している予約を返す。足りるなら空
 * @param physical チャンネル ID から物理チャンネル（分からなければ undefined で、別のチャンネルとして数える）
 */
export const conflictingReserves = <R extends Reserve>(
  program: Span,
  reserves: readonly R[],
  physical: (channelId: number) => string | undefined,
  tunerCount: number,
): R[] => {
  const key = (channelId: number) => physical(channelId) ?? `id:${channelId}`;
  // 実際に録画される予約だけ（除外・競合・重複は録画されない）
  const active = reserves.filter(
    (r) =>
      !r.isSkip &&
      !r.isConflict &&
      !r.isOverlap &&
      r.startAt < program.endAt &&
      r.endAt > program.startAt,
  );
  // 使うチューナーの数が増えるのは、だれかが始まる時刻だけ
  const points = [
    program.startAt,
    ...active.map((r) => r.startAt).filter((t) => t > program.startAt),
  ];
  for (const t of points) {
    const recording = active.filter((r) => r.startAt <= t && t < r.endAt);
    const channels = new Set([key(program.channelId), ...recording.map((r) => key(r.channelId))]);
    if (channels.size > tunerCount) {
      return recording.filter((r) => key(r.channelId) !== key(program.channelId));
    }
  }
  return [];
};
