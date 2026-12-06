import { describe, expect, it } from 'vitest';
import { addWatched, claimRecord, historyTargetKey, RECORD_AGAIN_MS } from './watchHistory.ts';

const live = {
  kind: 'live' as const,
  channelId: 1,
  programId: 10,
  name: '番組',
  startAt: 0,
  endAt: 1,
};

describe('historyTargetKey', () => {
  it('録画は録画 ID、ライブは番組で見分ける', () => {
    expect(historyTargetKey({ ...live, kind: 'recorded', recordedId: 5 })).toBe('recorded:5');
    expect(historyTargetKey(live)).toBe('live:1:10');
    expect(historyTargetKey({ ...live, programId: undefined, startAt: 99 })).toBe('live:1:99');
  });
});

describe('addWatched', () => {
  it('再生中の進みだけを足す', () => {
    expect(addWatched(1, 10, 10.25, true)).toBe(1.25);
    expect(addWatched(1, 10, 10.25, false)).toBe(1);
    expect(addWatched(1, undefined, 10.25, true)).toBe(1);
  });

  it('シークの飛びは数えない', () => {
    expect(addWatched(1, 10, 100, true)).toBe(1);
    expect(addWatched(1, 10, 5, true)).toBe(1);
  });
});

describe('claimRecord', () => {
  it('同じものは間が空くまで記録しない', () => {
    const records = new Map<string, number>();
    expect(claimRecord('a', 0, records)).toBe(true);
    expect(claimRecord('a', 1000, records)).toBe(false);
    expect(claimRecord('b', 1000, records)).toBe(true);
    expect(claimRecord('a', RECORD_AGAIN_MS + 1, records)).toBe(true);
  });
});
