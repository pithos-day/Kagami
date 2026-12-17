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
const physical = (id: number) => {
  const key = (
    { 1: 'GR:19', 2: 'GR:19', 3: 'GR:21', 4: 'GR:23', 5: 'BS:BS15_0', 6: 'CS:CS2' } as Record<
      number,
      string
    >
  )[id];
  return key === undefined ? undefined : { physical: key, type: key.split(':')[0] ?? '' };
};
const count = (total: number) => ({ total, free: total });
// 地上波 2 本と、BS・CS を両方受信できる 2 本
const mixed = {
  total: 4,
  free: 4,
  groups: [
    { types: ['GR'], total: 2, free: 2 },
    { types: ['BS', 'CS'], total: 2, free: 2 },
  ],
};

describe('conflictingReserves', () => {
  it('チューナー 1 本で別のチャンネルが重なると競合する', () => {
    const got = conflictingReserves(
      { channelId: 3, startAt: 10, endAt: 20 },
      [reserve('ニュース', 1, 15, 30)],
      physical,
      count(1),
    );
    expect(got.map((r) => r.name)).toEqual(['ニュース']);
  });

  it('同じ物理チャンネルなら 1 本で録れる', () => {
    expect(
      conflictingReserves(
        { channelId: 2, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30)],
        physical,
        count(1),
      ),
    ).toEqual([]);
  });

  it('チューナーが足りる・時間が重ならない・除外された予約は競合しない', () => {
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30)],
        physical,
        count(2),
      ),
    ).toEqual([]);
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 20, 30)],
        physical,
        count(1),
      ),
    ).toEqual([]);
    expect(
      conflictingReserves(
        { channelId: 3, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30, true)],
        physical,
        count(1),
      ),
    ).toEqual([]);
  });

  it('総数が足りていても、同じ放送波のチューナーが足りなければ競合する', () => {
    const got = conflictingReserves(
      { channelId: 4, startAt: 10, endAt: 20 },
      [reserve('a', 1, 0, 30), reserve('b', 3, 0, 30), reserve('bs', 5, 0, 30)],
      physical,
      mixed,
    );
    // 地上波 3 番組で地上波のチューナー 2 本を超える。BS の予約は取り合わないので挙げない
    expect(got.map((r) => r.name)).toEqual(['a', 'b']);
  });

  it('別の放送波の予約は、チューナーを取り合わない', () => {
    expect(
      conflictingReserves(
        { channelId: 5, startAt: 10, endAt: 20 },
        [reserve('a', 1, 0, 30), reserve('b', 3, 0, 30), reserve('cs', 6, 0, 30)],
        physical,
        mixed,
      ),
    ).toEqual([]);
  });

  it('BS と CS を両方受信できるチューナーは、BS と CS で取り合う', () => {
    const shared = {
      total: 3,
      free: 3,
      groups: [
        { types: ['GR'], total: 2, free: 2 },
        { types: ['BS', 'CS'], total: 1, free: 1 },
      ],
    };
    const got = conflictingReserves(
      { channelId: 5, startAt: 10, endAt: 20 },
      [reserve('a', 1, 0, 30), reserve('cs', 6, 0, 30)],
      physical,
      shared,
    );
    expect(got.map((r) => r.name)).toEqual(['cs']);
  });
});
