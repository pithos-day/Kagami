import { describe, expect, it } from 'vitest';
import { formatRange, guideDayStart } from './time.ts';

const jst = (s: string) => Date.parse(`${s}+09:00`);

describe('guideDayStart', () => {
  it('4:00 より前は前日の 4:00 になる', () => {
    expect(guideDayStart(jst('2026-12-04T03:59:00'))).toBe(jst('2026-12-03T04:00:00'));
  });

  it('4:00 ちょうどはその日の 4:00 になる', () => {
    expect(guideDayStart(jst('2026-12-04T04:00:00'))).toBe(jst('2026-12-04T04:00:00'));
  });

  it('深夜 23 時台はその日の 4:00 になる', () => {
    expect(guideDayStart(jst('2026-12-04T23:30:00'))).toBe(jst('2026-12-04T04:00:00'));
  });
});

describe('formatRange', () => {
  it('日本時間で日付と時刻の範囲を表示する', () => {
    expect(formatRange(jst('2026-12-04T21:00:00'), jst('2026-12-04T21:54:00'))).toBe(
      '12/4(金) 21:00〜21:54',
    );
  });
});
