import { describe, expect, it } from 'vitest';
import { RECORDING_RULE_REASON, ruleMove } from './ruleOrder.ts';

describe('ruleMove', () => {
  const ids = [3, 5, 8];

  it('隣のルールと入れ替える', () => {
    expect(ruleMove(ids, 1, -1, new Set())).toEqual({ kind: 'swap', a: 5, b: 3 });
    expect(ruleMove(ids, 1, 1, new Set())).toEqual({ kind: 'swap', a: 5, b: 8 });
  });

  it('端からは外へ動かせない', () => {
    expect(ruleMove(ids, 0, -1, new Set())).toEqual({ kind: 'blocked' });
    expect(ruleMove(ids, 2, 1, new Set())).toEqual({ kind: 'blocked' });
  });

  it('録画中のルールは、動かすのも入れ替えられるのもだめ', () => {
    const recording = new Set([5]);
    expect(ruleMove(ids, 1, 1, recording)).toEqual({
      kind: 'blocked',
      reason: RECORDING_RULE_REASON,
    });
    expect(ruleMove(ids, 2, -1, recording)).toEqual({
      kind: 'blocked',
      reason: RECORDING_RULE_REASON,
    });
  });

  it('録画中の番組が分からなければ、server に任せる', () => {
    expect(ruleMove(ids, 1, 1, undefined)).toEqual({ kind: 'swap', a: 5, b: 8 });
  });
});
