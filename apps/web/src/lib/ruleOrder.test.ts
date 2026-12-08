import { describe, expect, it } from 'vitest';
import { dropIndex, moveItem, RECORDING_RULE_REASON, ruleMove } from './ruleOrder.ts';

describe('ruleMove', () => {
  const ids = [3, 5, 8, 9];

  it('隣へ動かすときは 2 つを入れ替える', () => {
    expect(ruleMove(ids, 1, 0, new Set())).toEqual({ kind: 'move', ids: [5, 3] });
    expect(ruleMove(ids, 1, 2, new Set())).toEqual({ kind: 'move', ids: [5, 8] });
  });

  it('離れた位置へ動かすときは、間のルールも並べて渡す', () => {
    expect(ruleMove(ids, 0, 3, new Set())).toEqual({ kind: 'move', ids: [3, 5, 8, 9] });
    expect(ruleMove(ids, 3, 1, new Set())).toEqual({ kind: 'move', ids: [9, 8, 5] });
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
    expect(ruleMove(ids, 2, 3, recording)).toEqual({ kind: 'move', ids: [8, 9] });
  });

  it('録画中の番組が分からなければ、server に任せる', () => {
    expect(ruleMove(ids, 1, 2, undefined)).toEqual({ kind: 'move', ids: [5, 8] });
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
