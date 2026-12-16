import { describe, expect, it } from 'vitest';
import { LIVE_DELAY_SEC, liveDelayReached, liveSeekLimit, liveStartPosition } from './liveStart.ts';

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
    expect(liveStartPosition([...previous, ...fresh(2)], 6)).toBe(6);
  });

  it('いまの区間が十分に長ければ hls.js に任せる', () => {
    expect(liveStartPosition([...previous, ...fresh(20)], 6)).toBe(-1);
  });

  it('切れ目がなければ hls.js に任せる', () => {
    expect(liveStartPosition(previous, 6)).toBe(-1);
    expect(liveStartPosition(fresh(2), 6)).toBe(-1);
  });

  it('セグメントがなければ hls.js に任せる', () => {
    expect(liveStartPosition([], 6)).toBe(-1);
  });
});

describe('liveSeekLimit', () => {
  it('最新から LIVE_DELAY_SEC 手前までしか進めない', () => {
    expect(liveSeekLimit(0, 60)).toBe(60 - LIVE_DELAY_SEC);
  });

  it('シークできる範囲が短ければ、その先頭より前にはしない', () => {
    expect(liveSeekLimit(10, 11)).toBe(10);
  });
});

describe('liveDelayReached', () => {
  it('最新が LIVE_DELAY_SEC 以上先にあれば始める', () => {
    expect(
      liveDelayReached({ currentTime: 6, seekableEnd: 6 + LIVE_DELAY_SEC, hasData: true }),
    ).toBe(true);
  });

  it('変換し始めたばかりで最新が近ければ待つ', () => {
    expect(liveDelayReached({ currentTime: 6, seekableEnd: 7, hasData: true })).toBe(false);
  });

  it('いまの位置のデータがまだなければ待つ（hls.js が開始位置へ動かす前）', () => {
    expect(liveDelayReached({ currentTime: 0, seekableEnd: 60, hasData: false })).toBe(false);
  });
});
