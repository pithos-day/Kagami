/**
 * 予約ルールの並べ替え。EPGStation はチューナーが足りないとき、ルール ID の小さいルールの予約を優先する。
 * 一覧は ID の順なので、上にあるルールほど優先する。動かすときは ID はそのままに中身を移す（server が行う）
 */

export type RuleMove =
  /** ids[0] の中身を ids の最後へ移し、間のルールを 1 つずつずらす（server の /api/kagami/rules/move に渡す） */
  | { kind: 'move'; ids: number[] }
  /** 動かさない（同じ位置・端）か、動かせない。動かせないときは reason がある */
  | { kind: 'blocked'; reason?: string };

export const RECORDING_RULE_REASON =
  '録画中のルールは、録画が終わるまで並べ替えられません（ほかのルールの間を通して動かすこともできません）。';

/**
 * 一覧の from 番目のルールを to 番目へ動かすときに、中身を移すルール。
 * 録画中のルールは、中身を変えると録画が止まるので、動かすのも間を通すのもだめ。
 * recordingRuleIds（録画中の番組のルール ID）がまだ取れていなければ、判定せずに server に任せる
 */
export const ruleMove = (
  ruleIds: readonly number[],
  from: number,
  to: number,
  recordingRuleIds: ReadonlySet<number> | undefined,
): RuleMove => {
  if (from === to || ruleIds[from] === undefined || ruleIds[to] === undefined) {
    return { kind: 'blocked' };
  }
  const ids = from < to ? ruleIds.slice(from, to + 1) : ruleIds.slice(to, from + 1).reverse();
  if (ids.some((id) => recordingRuleIds?.has(id))) {
    return { kind: 'blocked', reason: RECORDING_RULE_REASON };
  }
  return { kind: 'move', ids };
};

/** 一覧の from 番目を to 番目へ動かした並び */
export const moveItem = <T>(items: readonly T[], from: number, to: number): T[] => {
  const next = [...items];
  const [item] = next.splice(from, 1);
  if (item === undefined) return next;
  next.splice(to, 0, item);
  return next;
};

/**
 * ドラッグ中の行を置く位置。mids は今の並びの各行の縦の中心（画面の座標）、dragged は掴んでいる行の今の位置。
 * 掴んでいる行のほかに、中心がポインタより上にある行の数がそのまま行き先になる
 */
export const dropIndex = (mids: readonly number[], dragged: number, y: number): number =>
  mids.filter((mid, i) => i !== dragged && mid < y).length;
