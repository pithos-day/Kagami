import type { CmLibraryEntry, CmVerdict } from '../api/kagami/cmLibrary.ts';

/** 一覧で絞り込む判定。all はすべて */
export type CmVerdictFilter = CmVerdict | 'all';
export const CM_VERDICT_FILTERS: readonly CmVerdictFilter[] = ['', 'cm', 'notCm', 'all'];

/** 一覧の並び順。frequent は流れた番組の多い順（判定する価値の高いもの）、recent は最後に流れた新しい順 */
export type CmLibraryOrder = 'frequent' | 'recent';
export const CM_LIBRARY_ORDERS: readonly CmLibraryOrder[] = ['frequent', 'recent'];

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

/**
 * 判定したあとに見る CM。判定する前の一覧（shown）で、id の次にあるもの。最後なら undefined（閉じる）。
 * 一覧は判定すると並びが変わる（未判定で絞っていれば消える）ので、押したときの一覧で決める
 */
export const nextCmToReview = (
  shown: readonly CmLibraryEntry[],
  id: string,
): CmLibraryEntry | undefined => {
  const i = shown.findIndex((e) => e.id === id);
  return i < 0 ? undefined : shown[i + 1];
};
