import { describe, expect, it } from 'vitest';
import { programBlock, timeAt, timeOffset } from './layout.ts';

const HOUR = 60 * 60 * 1000;
const windowStart = 0;
const windowEnd = 24 * HOUR;
const PX = 3;

describe('programBlock', () => {
  it('範囲内の番組は開始位置と長さをそのまま使う', () => {
    expect(programBlock({ startAt: HOUR, endAt: 2 * HOUR }, windowStart, windowEnd, PX)).toEqual({
      top: 60 * PX,
      height: 60 * PX,
    });
  });

  it('範囲の先頭をまたぐ番組は先頭で切り詰める', () => {
    expect(
      programBlock({ startAt: -HOUR / 2, endAt: HOUR / 2 }, windowStart, windowEnd, PX),
    ).toEqual({ top: 0, height: 30 * PX });
  });

  it('範囲の末尾をまたぐ番組は末尾で切り詰める', () => {
    expect(
      programBlock({ startAt: 23.5 * HOUR, endAt: 24.5 * HOUR }, windowStart, windowEnd, PX),
    ).toEqual({ top: 23.5 * 60 * PX, height: 30 * PX });
  });

  it('範囲と重ならない番組は null', () => {
    expect(
      programBlock({ startAt: 24 * HOUR, endAt: 25 * HOUR }, windowStart, windowEnd, PX),
    ).toBeNull();
  });

  it('1 分あたりの高さに比例する', () => {
    expect(programBlock({ startAt: HOUR, endAt: 2 * HOUR }, windowStart, windowEnd, 6)).toEqual({
      top: 360,
      height: 360,
    });
  });
});

describe('timeOffset と timeAt', () => {
  it('時刻と高さを相互に変換する', () => {
    expect(timeOffset(HOUR, windowStart, PX)).toBe(60 * PX);
    expect(timeAt(60 * PX, windowStart, PX)).toBe(HOUR);
    expect(timeAt(timeOffset(HOUR, windowStart, 1.7), windowStart, 1.7)).toBeCloseTo(HOUR);
  });
});
