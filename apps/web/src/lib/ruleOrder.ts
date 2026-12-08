/**
 * 予約ルールの並べ替え。EPGStation はチューナーが足りないとき、ルール ID の小さいルールの予約を優先する。
 * 一覧は ID の順なので、上にあるルールほど優先する。動かすときは隣のルールと中身を入れ替える（server が行う）
 */

export type RuleMove =
  /** a と b の中身を入れ替える */
  | { kind: 'swap'; a: number; b: number }
  /** 動かせない。端なら reason はない */
  | { kind: 'blocked'; reason?: string };

export const RECORDING_RULE_REASON =
  '録画中のルールは、録画が終わるまで並べ替えられません（隣のルールとも入れ替えられません）。';

/**
 * 一覧の index 番目のルールを step（-1 で上、1 で下）へ動かすときの入れ替え先。
 * 録画中のルールは、中身を変えると録画が止まるので動かせない。
 * recordingRuleIds（録画中の番組のルール ID）がまだ取れていなければ、判定せずに server に任せる
 */
export const ruleMove = (
  ruleIds: readonly number[],
  index: number,
  step: -1 | 1,
  recordingRuleIds: ReadonlySet<number> | undefined,
): RuleMove => {
  const a = ruleIds[index];
  const b = ruleIds[index + step];
  if (a === undefined || b === undefined) return { kind: 'blocked' };
  if (recordingRuleIds?.has(a) || recordingRuleIds?.has(b)) {
    return { kind: 'blocked', reason: RECORDING_RULE_REASON };
  }
  return { kind: 'swap', a, b };
};
