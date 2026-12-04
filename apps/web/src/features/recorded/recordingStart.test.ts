import { describe, expect, it } from 'vitest';
import { recordingStartAt } from './recordingStart.ts';

const start = Date.parse('2026-12-04T15:10:00+09:00');
const end = Date.parse('2026-12-04T16:00:00+09:00');

describe('recordingStartAt', () => {
  it('番組を通して録ったなら、番組の開始時刻', () => {
    expect(recordingStartAt(start, end, 3006.9)).toBe(start);
    expect(recordingStartAt(start, end, undefined)).toBe(start);
  });

  it('途中から録ったなら、番組の終わりから長さを引く', () => {
    expect(recordingStartAt(start, end, 1200)).toBe(end - 1_200_000);
  });
});
