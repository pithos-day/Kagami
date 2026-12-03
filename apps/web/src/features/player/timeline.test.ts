import { describe, expect, it } from 'vitest';
import { availableRanges, mediaTimeAt, timedFragments, wallTimeAt } from './timeline.ts';

// 8:00:00 から 3 本見て、8:05:00 から 2 本見た（再生位置はつながっている）
const T = Date.UTC(2026, 11, 4, 8);
const fragments = timedFragments([
  { start: 0, duration: 2, programDateTime: T },
  { start: 2, duration: 2, programDateTime: null },
  { start: 4, duration: 2, programDateTime: null },
  { start: 6, duration: 2, programDateTime: T + 300_000 },
  { start: 8, duration: 2, programDateTime: null },
]);

describe('timeline', () => {
  it('見た区間をまとめる', () => {
    expect(availableRanges(fragments)).toEqual([
      { from: T, to: T + 6000 },
      { from: T + 300_000, to: T + 304_000 },
    ]);
  });

  it('放送時刻と再生位置を変換する', () => {
    expect(mediaTimeAt(fragments, T + 3000)).toBe(3);
    expect(mediaTimeAt(fragments, T + 301_000)).toBe(7);
    // 見ていない区間は、次に見た区間の先頭へ
    expect(mediaTimeAt(fragments, T + 100_000)).toBe(6);
    expect(wallTimeAt(fragments, 3)).toBe(T + 3000);
    expect(wallTimeAt(fragments, 7)).toBe(T + 301_000);
  });
});
