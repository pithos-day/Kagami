type Program = { startAt: number; endAt: number };

/**
 * いま放送中の番組。取得したあとに終わってしまい、次の番組がまだ取れていないときは、
 * 最後に始まった番組をそのまま返す（再取得までチャンネルが一覧から消えないように）
 */
export const onAirProgram = <P extends Program>(
  programs: readonly P[],
  now: number,
): P | undefined => {
  const started = programs.filter((p) => p.startAt <= now);
  return (
    started.find((p) => now < p.endAt) ??
    started.reduce<P | undefined>(
      (latest, p) => (!latest || p.startAt > latest.startAt ? p : latest),
      undefined,
    )
  );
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
