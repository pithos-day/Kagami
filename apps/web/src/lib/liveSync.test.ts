import { describe, expect, it } from 'vitest';
import { clockOffset, followsLive, LIVE_SYNC_DELAY_MS, liveSyncAction } from './liveSync.ts';

const now = 1_800_000_000_000;
const target = now - LIVE_SYNC_DELAY_MS;

describe('liveSyncAction', () => {
  it('そろっていれば普通の速さで流す', () => {
    expect(liveSyncAction(target + 20, now)).toEqual({ kind: 'rate', rate: 1 });
  });

  it('少し先なら遅く、少し後ろなら速く流す', () => {
    expect(liveSyncAction(target + 40, now)).toEqual({ kind: 'rate', rate: 0.98 });
    expect(liveSyncAction(target - 40, now)).toEqual({ kind: 'rate', rate: 1.02 });
  });

  it('速さの変え幅には上限がある', () => {
    expect(liveSyncAction(target + 360, now)).toEqual({ kind: 'rate', rate: 0.95 });
    expect(liveSyncAction(target - 900, now)).toEqual({ kind: 'rate', rate: 1.05 });
  });

  it('1 秒より離れていれば、目標へ飛ぶ', () => {
    expect(liveSyncAction(target + 2500, now)).toEqual({ kind: 'seek', by: -2.5 });
    expect(liveSyncAction(target - 1500, now)).toEqual({ kind: 'seek', by: 1.5 });
  });

  it('読み込みで止まって大きく遅れても、目標へ飛ぶ', () => {
    expect(liveSyncAction(target - 8000, now)).toEqual({ kind: 'seek', by: 8 });
  });
});

describe('followsLive', () => {
  it('動かした先が合わせる位置の近くなら合わせ続け、離れていれば合わせない', () => {
    expect(followsLive(target - 2500, now)).toBe(true);
    expect(followsLive(target - 30_000, now)).toBe(false);
  });
});

describe('clockOffset', () => {
  it('往復のいちばん短かった回で、server が往復の真ん中で答えたとみなす', () => {
    expect(
      clockOffset([
        { sent: 1000, server: 1600, received: 1200 },
        { sent: 2000, server: 2520, received: 2040 },
      ]),
    ).toBe(500);
  });

  it('聞けていなければ 0', () => {
    expect(clockOffset([])).toBe(0);
  });
});
