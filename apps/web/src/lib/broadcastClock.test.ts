import { describe, expect, it } from 'vitest';
import { CLOCK_WIDTH_EM, clockCells } from './broadcastClock.ts';

const at = (h: number, m: number) => new Date(2026, 0, 1, h, m, 30).getTime();

describe('clockCells', () => {
  it('9 時台までは時の 10 の位を空けて、枠の位置は変えない', () => {
    const nine = clockCells(at(9, 5));
    const ten = clockCells(at(10, 5));
    expect(nine.map((c) => c.char)).toEqual(['', '9', ':', '0', '5']);
    expect(ten.map((c) => c.char)).toEqual(['1', '0', ':', '0', '5']);
    expect(nine.map((c) => c.x)).toEqual(ten.map((c) => c.x));
  });

  it('どの時刻でも全体の幅は同じ', () => {
    for (const time of [at(0, 0), at(11, 11), at(23, 59)]) {
      const cells = clockCells(time);
      const last = cells[cells.length - 1];
      expect(last.x + last.width).toBeCloseTo(CLOCK_WIDTH_EM);
    }
  });
});
