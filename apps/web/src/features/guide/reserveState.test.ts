import { describe, expect, it } from 'vitest';
import { reserveMarksByProgram } from './reserveState.ts';

describe('reserveMarksByProgram', () => {
  it('programId ごとに reserveId と状態を引ける', () => {
    const marks = reserveMarksByProgram({
      normal: [{ reserveId: 1, programId: 100, ruleId: 5 }],
      conflicts: [{ reserveId: 2, programId: 200 }],
      skips: [],
      overlaps: [{ reserveId: 3 }],
    });
    expect(marks.get(100)).toEqual({ reserveId: 1, state: 'normal', ruleId: 5 });
    expect(marks.get(200)).toEqual({ reserveId: 2, state: 'conflict', ruleId: undefined });
    expect(marks.size).toBe(2);
  });

  it('未取得なら空', () => {
    expect(reserveMarksByProgram(undefined).size).toBe(0);
  });
});
