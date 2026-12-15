import { describe, expect, it } from 'vitest';
import {
  clockOffset,
  type FollowState,
  followStep,
  initialFollowState,
  parseSyncDelay,
  syncAction,
  tvWallNow,
} from './tvSync.ts';

describe('tvWallNow', () => {
  it('報告からの時間（server の時計）だけ進め、映像の遅れを引く', () => {
    expect(tvWallNow({ wall: 10_000, at: 5_000 }, 5_300, true)).toBe(10_300);
    expect(tvWallNow({ wall: 10_000, at: 5_000 }, 5_300, true, 120)).toBe(10_180);
  });

  it('止まっている・再生していないときは報告の位置のまま', () => {
    expect(tvWallNow({ wall: 10_000, at: 5_000, paused: true }, 9_000, true)).toBe(10_000);
    expect(tvWallNow({ wall: 10_000, at: 5_000 }, 9_000, false)).toBe(10_000);
  });

  it('server の時計の時刻がない報告からは見積もらない', () => {
    expect(tvWallNow({ wall: 10_000 }, 9_000, true)).toBeUndefined();
  });
});

describe('syncAction', () => {
  const available = [{ from: 0, to: 100_000 }];

  it('そろっていれば普通の速さで流す', () => {
    expect(syncAction(50_020, 50_000, available)).toEqual({ kind: 'rate', rate: 1 });
  });

  it('少し先なら遅く、少し後ろなら速く流し、変え幅には上限がある', () => {
    expect(syncAction(50_100, 50_000, available)).toEqual({ kind: 'rate', rate: 0.95 });
    expect(syncAction(49_920, 50_000, available)).toEqual({ kind: 'rate', rate: 1.04 });
    expect(syncAction(51_000, 50_000, available)).toEqual({ kind: 'rate', rate: 0.95 });
  });

  it('大きくずれていれば、読み込んである区間なら飛ぶ', () => {
    expect(syncAction(60_000, 50_000, available)).toEqual({ kind: 'seek', wall: 50_000 });
  });

  it('飛ぶ先をまだ読み込んでいなければ、飛ばずに待つ', () => {
    expect(syncAction(60_000, 150_000, available)).toEqual({ kind: 'wait' });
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

describe('parseSyncDelay', () => {
  it('保存した整数を読み、なければ・壊れていれば 0', () => {
    expect(parseSyncDelay('120')).toBe(120);
    expect(parseSyncDelay('-50')).toBe(-50);
    expect(parseSyncDelay(undefined)).toBe(0);
    expect(parseSyncDelay('abc')).toBe(0);
  });
});

/**
 * 手元の画面を 250ms ごとに動かして、TV を追いかける様子を見る。飛ぶと latency ミリ秒のあいだ読み込みで止まる
 */
const simulate = ({
  start,
  latency,
  seconds,
  tvHeldFrom = Number.POSITIVE_INFINITY,
}: {
  /** 手元が TV よりどれだけ先から始まるか */
  start: number;
  latency: number;
  seconds: number;
  /** この時刻から TV が止まる */
  tvHeldFrom?: number;
}) => {
  const tick = 250;
  const available = [{ from: 0, to: 10_000_000 }];
  let tv = 1_000_000;
  let local = tv + start;
  let rate = 1;
  let paused = false;
  let readyAt = 0;
  let seeks = 0;
  let state: FollowState = initialFollowState;
  for (let now = 0; now <= seconds * 1000; now += tick) {
    const tvHeld = now >= tvHeldFrom;
    const { action, state: next } = followStep(
      { local, target: tv, available, tvHeld, ready: now >= readyAt, now },
      state,
    );
    state = next;
    if (action.kind === 'seek' || (action.kind === 'pause' && action.seek !== undefined)) {
      local = action.kind === 'seek' ? action.wall : (action.seek ?? local);
      readyAt = now + latency;
      seeks += 1;
      rate = 1;
    }
    if (action.kind === 'rate') rate = action.rate;
    if (action.kind === 'wait') rate = 1;
    paused = action.kind === 'pause';
    if (!tvHeld) tv += tick;
    if (now >= readyAt && !paused) local += tick * rate;
  }
  return { ahead: local - tv, seeks };
};

describe('followStep', () => {
  it('飛ぶのに時間がかかっても、飛び続けずにそろう', () => {
    const { ahead, seeks } = simulate({ start: 5000, latency: 2000, seconds: 30 });
    expect(seeks).toBeLessThanOrEqual(2);
    expect(Math.abs(ahead)).toBeLessThanOrEqual(100);
  });

  it('少しのずれは飛ばずに速さで詰める', () => {
    const { ahead, seeks } = simulate({ start: 800, latency: 2000, seconds: 30 });
    expect(seeks).toBe(0);
    expect(Math.abs(ahead)).toBeLessThanOrEqual(100);
  });

  it('TV が止まったら止めて、TV の位置に合わせる', () => {
    const { ahead } = simulate({ start: 0, latency: 500, seconds: 10, tvHeldFrom: 3000 });
    expect(Math.abs(ahead)).toBeLessThanOrEqual(300);
  });

  it('読み込み中は何もしない', () => {
    expect(
      followStep(
        { local: 0, target: 10_000, available: [], tvHeld: false, ready: false, now: 0 },
        initialFollowState,
      ).action,
    ).toEqual({ kind: 'hold' });
  });
});
