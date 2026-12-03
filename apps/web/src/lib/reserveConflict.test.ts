import { describe, expect, it } from 'vitest';
import { conflictingReserves } from './reserveConflict.ts';

const reserve = (
  name: string,
  channelId: number,
  startAt: number,
  endAt: number,
  skip = false,
) => ({
  name,
  channelId,
  startAt,
  endAt,
  isSkip: skip,
  isConflict: false,
  isOverlap: false,
});

// 1・2 は同じ物理チャンネル、3 は別
const physical = (id: number) => ({ 1: 'GR:19', 2: 'GR:19', 3: 'GR:21' })[id];

describe('conflictingReserves', () => {
  it('チューナー 1 本で別のチャンネルが重なると競合する', () => {
    const got = conflictingReserves(
      { channelId: 3, startAt: 10, endAt: 20 },
      [reserve('ニュース', 1, 15, 30)],
      physical,
      1,
    );
    expect(got.map((r) => r.name)).toEqual(['ニュース']);
  });

  it('同じ物理チャンネルなら 1 本で録れる', () => {
    expect(
      conflictingReserves(
        { channelId: 2, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30)],
        physical,
        1,
      ),
    ).toEqual([]);
  });

  it('チューナーが足りる・時間が重ならない・除外された予約は競合しない', () => {
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30)],
        physical,
        2,
      ),
    ).toEqual([]);
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 20, 30)],
        physical,
        1,
      ),
    ).toEqual([]);
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30, true)],
        physical,
        1,
      ),
    ).toEqual([]);
  });
});
