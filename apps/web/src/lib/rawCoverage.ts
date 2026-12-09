/**
 * 終わった番組を、視聴したときに受信した TS（server の /api/kagami/rawts）から保存できるかの判定。
 * 途切れの見なし方と、保存できる最小の長さは server・transcoder と同じにする
 */

/** 残っている TS の区間（ミリ秒） */
export type RawRange = { startAt: number; endAt: number };

/** これより短い途切れは、途切れとみなさない */
const GAP_TOLERANCE_MS = 3000;
/** これより短くしか残っていなければ保存できない */
const MIN_COVERED_MS = 5000;

export type ProgramCoverage = {
  /** 番組の中の残っている区間。番組の長さに対する割合（0〜1） */
  segments: { from: number; to: number }[];
  coveredMs: number;
  /** 番組の長さに対する残っている割合（0〜1） */
  ratio: number;
  /** 残っている部分の間で途切れている（番組の始まり・終わりの足りないところは含めない。そこは保存しない） */
  gaps: boolean;
  /** 保存できるだけ残っている */
  saveable: boolean;
  /** 番組の時間で一番古く残っている部分が消え始める見込みの時刻。残っていなければ undefined */
  expiresAt?: number;
};

/** 番組 startAt〜endAt のうち、ranges（時刻の順）で残っている部分 */
export const programCoverage = (
  ranges: readonly RawRange[] | undefined,
  startAt: number,
  endAt: number,
  keepMs: number,
): ProgramCoverage => {
  const length = endAt - startAt;
  const segments: ProgramCoverage['segments'] = [];
  let coveredMs = 0;
  let gaps = false;
  let cursor: number | undefined;
  let firstStart: number | undefined;
  for (const range of ranges ?? []) {
    const from = Math.max(range.startAt, startAt);
    const to = Math.min(range.endAt, endAt);
    if (to <= from) continue;
    if (cursor !== undefined && from - cursor > GAP_TOLERANCE_MS) gaps = true;
    firstStart ??= from;
    coveredMs += to - from;
    cursor = Math.max(cursor ?? to, to);
    segments.push({ from: (from - startAt) / length, to: (to - startAt) / length });
  }
  return {
    segments,
    coveredMs,
    ratio: length > 0 ? coveredMs / length : 0,
    gaps,
    saveable: coveredMs >= MIN_COVERED_MS,
    expiresAt: firstStart === undefined ? undefined : firstStart + keepMs,
  };
};

/** 保存のボタンの状態 */
export type RawSaveState =
  /** 出さない（保存できない設定、まだ終わっていない番組、残り具合をまだ取れていない） */
  | { kind: 'hidden' }
  /** 押せない。reason は理由 */
  | { kind: 'blocked'; reason: 'none' | 'saving' | 'storage' }
  /** 押せる。confirmGaps なら途切れを確かめてから */
  | { kind: 'ready'; confirmGaps: boolean };

export const rawSaveState = ({
  enabled,
  ended,
  coverage,
  saving,
  storageBlocked,
}: {
  /** server が保存できる設定か。まだ取れていなければ undefined */
  enabled: boolean | undefined;
  ended: boolean;
  coverage: ProgramCoverage | undefined;
  /** この番組をいま保存している */
  saving: boolean;
  /** 録画の容量の上限で新しく録画できない */
  storageBlocked: boolean;
}): RawSaveState => {
  if (!enabled || !ended || !coverage) return { kind: 'hidden' };
  if (saving) return { kind: 'blocked', reason: 'saving' };
  if (!coverage.saveable) return { kind: 'blocked', reason: 'none' };
  if (storageBlocked) return { kind: 'blocked', reason: 'storage' };
  return { kind: 'ready', confirmGaps: coverage.gaps };
};
