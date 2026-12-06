import { describe, expect, it } from 'vitest';
import { offAirUntil } from './offAir.ts';

const at = (hour: number) => Date.UTC(2026, 11, 6, hour);
const schedule = (name: string) => [
  { channel: { id: 1 }, programs: [{ name, startAt: at(1), endAt: at(5) }] },
];

describe('offAirUntil', () => {
  it('放送休止の番組の間なら、その終わりを返す', () => {
    expect(offAirUntil(schedule('放送休止'), 1, at(2))).toBe(at(5));
  });

  it('ふつうの番組なら休止ではない', () => {
    expect(offAirUntil(schedule('ニュース'), 1, at(2))).toBeUndefined();
  });

  it('番組の時間の外や、ほかのチャンネル、番組表がないときは分からない', () => {
    expect(offAirUntil(schedule('放送休止'), 1, at(6))).toBeUndefined();
    expect(offAirUntil(schedule('放送休止'), 2, at(2))).toBeUndefined();
    expect(offAirUntil(undefined, 1, at(2))).toBeUndefined();
  });
});
