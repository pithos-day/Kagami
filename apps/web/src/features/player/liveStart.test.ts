import { describe, expect, it } from 'vitest';
import { liveStartPosition, liveStartWait } from './liveStart.ts';

// 前に見た区間（2 秒 × 3 本）のあとに、いま変換し始めた 0.5 秒のセグメントが続く
const previous = [
  { start: 0, duration: 2, cc: 0 },
  { start: 2, duration: 2, cc: 0 },
  { start: 4, duration: 2, cc: 0 },
];
const fresh = (count: number) =>
  Array.from({ length: count }, (_, i) => ({ start: 6 + i * 0.5, duration: 0.5, cc: 1 }));

describe('liveStartPosition', () => {
  it('いまの区間が短く、hls.js の開始位置が切れ目より前に入るなら、いまの区間の先頭から始める', () => {
    expect(liveStartPosition([...previous, ...fresh(2)], 2, 3)).toBe(6);
  });

  it('いまの区間が十分に長ければ hls.js に任せる', () => {
    expect(liveStartPosition([...previous, ...fresh(20)], 2, 3)).toBe(-1);
  });

  it('切れ目がなければ hls.js に任せる', () => {
    expect(liveStartPosition(previous, 2, 3)).toBe(-1);
    expect(liveStartPosition(fresh(2), 2, 3)).toBe(-1);
  });

  it('セグメントがなければ hls.js に任せる', () => {
    expect(liveStartPosition([], 2, 3)).toBe(-1);
  });
});

describe('liveStartWait', () => {
  it('いまの区間の先頭から始めるなら、末尾との差が liveSyncDurationCount × TARGETDURATION に届くまで待つ', () => {
    // いまの区間は 6〜7 秒。5 × 2 = 10 秒の差が要るので、あと 9 秒
    expect(liveStartWait([...previous, ...fresh(2)], 2, 5)).toBe(9);
  });

  it('hls.js に任せるなら待たない', () => {
    expect(liveStartWait([...previous, ...fresh(40)], 2, 5)).toBe(0);
    expect(liveStartWait(previous, 2, 5)).toBe(0);
    expect(liveStartWait([], 2, 5)).toBe(0);
  });
});
