/**
 * 予約ルールの並べ替え。EPGStation はチューナーが足りないとき、ルール ID の小さいルールの予約を優先する。
 * 一覧は ID の順なので、上にあるルールほど優先する。
 * 画面では並べ替えた順（下書き）を持っておき、保存したときにまとめて server に送る。
 * server は ID はそのままに中身を移して、その順にする
 */

import { t } from '../i18n/index.ts';

export type RuleMove =
  /** 動かせる */
  | { kind: 'move' }
  /** 動かさない（同じ位置・端）か、動かせない。動かせないときは reason がある */
  | { kind: 'blocked'; reason?: string };

export const RECORDING_RULE_REASON = t('rules.order.recording');

/**
 * 一覧の from 番目のルールを to 番目へ動かせるか。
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
  const ids = from < to ? ruleIds.slice(from, to + 1) : ruleIds.slice(to, from + 1);
  if (ids.some((id) => recordingRuleIds?.has(id))) {
    return { kind: 'blocked', reason: RECORDING_RULE_REASON };
  }
  return { kind: 'move' };
};

/**
 * 並べ替えの下書き（ruleIds の並べ替えた順）を、取り直した一覧 ruleIds に合わせる。
 * 消えたルールは除き、増えたルール（ID が大きいので一覧の下）は下に足す。
 * 一覧と同じ並びになれば undefined（変更なし）
 */
export const mergeRuleOrder = (
  ruleIds: readonly number[],
  draft: readonly number[] | undefined,
): number[] | undefined => {
  if (!draft) return undefined;
  const current = new Set(ruleIds);
  const kept = draft.filter((id) => current.has(id));
  const known = new Set(kept);
  const merged = [...kept, ...ruleIds.filter((id) => !known.has(id))];
  return merged.every((id, i) => id === ruleIds[i]) ? undefined : merged;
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

/** 下書き draft の順にすると位置の変わるルール（ruleIds は一覧の順） */
export const movedRuleIds = (ruleIds: readonly number[], draft: readonly number[]): number[] =>
  draft.filter((id, i) => id !== ruleIds[i]);

/**
 * 下書きを保存できないときの理由。録画中のルールの位置が変わるなら保存できない（中身を変えると録画が止まる）。
 * 下書きを作ったあとで録画が始まったときのためのもので、動かすときにも ruleMove で止めている
 */
export const ruleOrderSaveBlock = (
  ruleIds: readonly number[],
  draft: readonly number[],
  recordingRuleIds: ReadonlySet<number> | undefined,
): string | undefined =>
  movedRuleIds(ruleIds, draft).some((id) => recordingRuleIds?.has(id))
    ? RECORDING_RULE_REASON
    : undefined;
