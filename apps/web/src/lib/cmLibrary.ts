import type { CmLibraryEntry, CmVerdict } from '../api/kagami/cmLibrary.ts';

/** 一覧で絞り込む判定。all はすべて */
export type CmVerdictFilter = CmVerdict | 'all';

/** 一覧の並び順。frequent は流れた番組の多い順（判定する価値の高いもの）、recent は最後に流れた新しい順 */
export type CmLibraryOrder = 'frequent' | 'recent';

const byRecent = (a: CmLibraryEntry, b: CmLibraryEntry) =>
  b.lastAiredAt - a.lastAiredAt || a.id.localeCompare(b.id);

/** 集めた CM を、判定で絞り込んで並べる */
export const arrangeCmLibrary = (
  entries: readonly CmLibraryEntry[],
  verdict: CmVerdictFilter,
  order: CmLibraryOrder,
): CmLibraryEntry[] =>
  entries
    .filter((e) => verdict === 'all' || e.verdict === verdict)
    .sort((a, b) =>
      order === 'recent'
        ? byRecent(a, b)
        : b.programs.length - a.programs.length || b.airings - a.airings || byRecent(a, b),
    );

/** 判定ごとの数 */
export const countVerdicts = (entries: readonly CmLibraryEntry[]) => {
  const counts: Record<CmVerdict, number> = { '': 0, cm: 0, notCm: 0 };
  for (const e of entries) counts[e.verdict]++;
  return counts;
};
