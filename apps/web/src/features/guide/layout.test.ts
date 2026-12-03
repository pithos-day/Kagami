import { describe, expect, it } from 'vitest';
import { nowOffset, PX_PER_MINUTE, programBlock } from './layout.ts';

const HOUR = 60 * 60 * 1000;
const windowStart = 0;
const windowEnd = 24 * HOUR;

describe('programBlock', () => {
  it('範囲内の番組は開始位置と長さをそのまま使う', () => {
    expect(programBlock({ startAt: HOUR, endAt: 2 * HOUR }, windowStart, windowEnd)).toEqual({
      top: 60 * PX_PER_MINUTE,
      height: 60 * PX_PER_MINUTE,
    });
  });

  it('範囲の先頭をまたぐ番組は先頭で切り詰める', () => {
    expect(programBlock({ startAt: -HOUR / 2, endAt: HOUR / 2 }, windowStart, windowEnd)).toEqual({
      top: 0,
      height: 30 * PX_PER_MINUTE,
    });
  });

  it('範囲の末尾をまたぐ番組は末尾で切り詰める', () => {
    expect(
      programBlock({ startAt: 23.5 * HOUR, endAt: 24.5 * HOUR }, windowStart, windowEnd),
    ).toEqual({ top: 23.5 * 60 * PX_PER_MINUTE, height: 30 * PX_PER_MINUTE });
  });

  it('範囲と重ならない番組は null', () => {
    expect(
      programBlock({ startAt: 24 * HOUR, endAt: 25 * HOUR }, windowStart, windowEnd),
    ).toBeNull();
  });
});

describe('nowOffset', () => {
  it('範囲内なら位置を返す', () => {
    expect(nowOffset(HOUR, windowStart, windowEnd)).toBe(60 * PX_PER_MINUTE);
  });

  it('範囲外なら null', () => {
    expect(nowOffset(24 * HOUR, windowStart, windowEnd)).toBeNull();
  });
});
