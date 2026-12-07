type Program = { startAt: number; endAt: number };

/**
 * いま放送中の番組。番組表（/schedules/broadcasting）はサーバーが放送中と判断した番組を返すので、
 * 手元の時刻とずれていてもチャンネルを一覧から消さない。
 * - 取得したあとに終わり、次の番組がまだ取れていないときは、最後に始まった番組
 * - 再取得で次の番組が取れたが、手元の時刻（30 秒ごとに進む）がまだ追いついていないときは、一番早く始まる番組
 */
export const onAirProgram = <P extends Program>(
  programs: readonly P[],
  now: number,
): P | undefined => {
  const byStart = [...programs].sort((a, b) => a.startAt - b.startAt);
  const started = byStart.filter((p) => p.startAt <= now);
  return started.find((p) => now < p.endAt) ?? started.at(-1) ?? byStart[0];
};

/** 番組の進み具合（0〜1）。終わった番組は 1 で止める */
export const programProgress = (program: Program, now: number): number =>
  Math.min(1, Math.max(0, (now - program.startAt) / (program.endAt - program.startAt)));

/**
 * 次に番組が終わる時刻。データを取ったあとに終わる番組のうち一番早いもの。
 * この時刻を過ぎたら再取得して次の番組を取る。なければ undefined
 */
export const nextProgramEnd = (programs: readonly Program[], fetchedAt: number) =>
  programs.reduce<number | undefined>(
    (earliest, p) =>
      p.endAt > fetchedAt && (earliest === undefined || p.endAt < earliest) ? p.endAt : earliest,
    undefined,
  );
