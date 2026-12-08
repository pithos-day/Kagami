import { describe, expect, it } from 'vitest';
import {
  dropIndex,
  mergeRuleOrder,
  movedRuleIds,
  moveItem,
  RECORDING_RULE_REASON,
  ruleMove,
  ruleOrderSaveBlock,
} from './ruleOrder.ts';

describe('ruleMove', () => {
  const ids = [3, 5, 8, 9];

  it('隣へ動かせる', () => {
    expect(ruleMove(ids, 1, 0, new Set())).toEqual({ kind: 'move' });
    expect(ruleMove(ids, 1, 2, new Set())).toEqual({ kind: 'move' });
  });

  it('離れた位置へも動かせる', () => {
    expect(ruleMove(ids, 0, 3, new Set())).toEqual({ kind: 'move' });
    expect(ruleMove(ids, 3, 1, new Set())).toEqual({ kind: 'move' });
  });

  it('同じ位置や一覧の外へは動かさない', () => {
    expect(ruleMove(ids, 1, 1, new Set())).toEqual({ kind: 'blocked' });
    expect(ruleMove(ids, 0, -1, new Set())).toEqual({ kind: 'blocked' });
    expect(ruleMove(ids, 3, 4, new Set())).toEqual({ kind: 'blocked' });
  });

  it('録画中のルールは、動かすのも間を通すのもだめ', () => {
    const recording = new Set([5]);
    const blocked = { kind: 'blocked', reason: RECORDING_RULE_REASON };
    expect(ruleMove(ids, 1, 2, recording)).toEqual(blocked);
    expect(ruleMove(ids, 0, 2, recording)).toEqual(blocked);
    expect(ruleMove(ids, 2, 3, recording)).toEqual({ kind: 'move' });
  });

  it('録画中の番組が分からなければ、server に任せる', () => {
    expect(ruleMove(ids, 1, 2, undefined)).toEqual({ kind: 'move' });
  });
});

describe('moveItem', () => {
  it('from 番目を to 番目へ動かす', () => {
    expect(moveItem(['a', 'b', 'c', 'd'], 0, 2)).toEqual(['b', 'c', 'a', 'd']);
    expect(moveItem(['a', 'b', 'c', 'd'], 3, 1)).toEqual(['a', 'd', 'b', 'c']);
  });
});

describe('dropIndex', () => {
  // 行の中心が 10, 30, 50, 70。1 番目を掴んでいる
  const mids = [10, 30, 50, 70];

  it('中心がポインタより上にある、ほかの行の数', () => {
    expect(dropIndex(mids, 1, 0)).toBe(0);
    expect(dropIndex(mids, 1, 20)).toBe(1);
    expect(dropIndex(mids, 1, 55)).toBe(2);
    expect(dropIndex(mids, 1, 100)).toBe(3);
  });
});

describe('mergeRuleOrder', () => {
  it('消えたルールを除き、増えたルールを下に足す', () => {
    expect(mergeRuleOrder([1, 2, 4, 6], [3, 2, 1, 4])).toEqual([2, 1, 4, 6]);
  });

  it('一覧と同じ並びになれば変更なし', () => {
    expect(mergeRuleOrder([1, 2, 4], [1, 2, 4])).toBeUndefined();
    expect(mergeRuleOrder([1, 4], [2, 1, 4])).toBeUndefined();
    expect(mergeRuleOrder([1, 2], undefined)).toBeUndefined();
  });
});

describe('movedRuleIds と ruleOrderSaveBlock', () => {
  it('位置の変わるルール', () => {
    expect(movedRuleIds([1, 2, 3, 4], [2, 1, 3, 4])).toEqual([2, 1]);
  });

  it('録画中のルールの位置が変わるなら保存できない', () => {
    expect(ruleOrderSaveBlock([1, 2, 3, 4], [2, 1, 3, 4], new Set([3]))).toBeUndefined();
    expect(ruleOrderSaveBlock([1, 2, 3, 4], [2, 3, 1, 4], new Set([3]))).toBe(
      RECORDING_RULE_REASON,
    );
    expect(ruleOrderSaveBlock([1, 2, 3, 4], [2, 3, 1, 4], undefined)).toBeUndefined();
  });
});
