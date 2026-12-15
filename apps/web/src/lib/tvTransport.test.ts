import { describe, expect, it } from 'vitest';
import type { TvTransport } from '../api/kagami/tvs.ts';
import {
  clampSeek,
  currentTransport,
  estimateWall,
  nextCommand,
  seekSettled,
  seekTarget,
  transportBar,
  transportCm,
  transportCmSkip,
  transportLabel,
  transportRatio,
} from './tvTransport.ts';

const transport: TvTransport = {
  wall: 1_500_000,
  from: 1_000_000,
  to: 2_000_000,
  ranges: [
    [1_000_000, 1_200_000],
    [1_400_000, 1_800_000],
  ],
};

describe('currentTransport', () => {
  it('流しているチャンネルの報告を使う', () => {
    expect(
      currentTransport({
        power: true,
        channelId: 5,
        playback: { status: 'playing', channelId: 5, transport },
      }),
    ).toBe(transport);
  });

  it('チャンネルや録画を変えた直後の、前のものの報告は使わない', () => {
    expect(
      currentTransport({
        power: true,
        channelId: 9,
        playback: { status: 'playing', channelId: 5, transport },
      }),
    ).toBeUndefined();
    expect(
      currentTransport({
        power: true,
        recorded: { id: 3, videoFileId: 31, name: '', requestedAt: 1, position: 0 },
        playback: { status: 'playing', channelId: 5, transport },
      }),
    ).toBeUndefined();
  });

  it('流している録画の報告を使う', () => {
    expect(
      currentTransport({
        power: true,
        recorded: { id: 3, videoFileId: 31, name: '', requestedAt: 1, position: 0 },
        playback: { status: 'playing', channelId: 0, recordedId: 3, transport },
      }),
    ).toBe(transport);
  });

  it('オフなら使わない', () => {
    expect(
      currentTransport({
        power: false,
        channelId: 5,
        playback: { status: 'playing', channelId: 5, transport },
      }),
    ).toBeUndefined();
  });
});

describe('estimateWall', () => {
  it('再生中は、報告からの時間と受け取ってからの時間だけ進める', () => {
    expect(estimateWall({ ...transport, age: 2000 }, 10_000, 13_000, true)).toBe(1_505_000);
  });

  it('一時停止中は進めない', () => {
    expect(estimateWall({ ...transport, paused: true, age: 2000 }, 10_000, 13_000, true)).toBe(
      1_500_000,
    );
  });

  it('再生していない（開き始め・止まっている・終わった）ときは進めない', () => {
    expect(estimateWall({ ...transport, age: 2000 }, 10_000, 13_000, false)).toBe(1_500_000);
  });

  it('バーの終わりより先へは進めない', () => {
    expect(estimateWall({ ...transport, wall: 1_999_000 }, 0, 10_000, true)).toBe(2_000_000);
  });
});

describe('clampSeek', () => {
  it('再生できる区間の中ならそのまま', () => {
    expect(clampSeek(1_100_000, transport)).toBe(1_100_000);
  });

  it('見ていない区間は一番近い区間の端にする', () => {
    expect(clampSeek(1_250_000, transport)).toBe(1_200_000);
    expect(clampSeek(1_350_000, transport)).toBe(1_400_000);
  });

  it('ライブで未来を選んだら最新（最後の区間の終わり）にする', () => {
    expect(clampSeek(1_900_000, transport)).toBe(1_800_000);
  });

  it('バーの外はバーの端にする', () => {
    expect(clampSeek(500_000, transport)).toBe(1_000_000);
    expect(clampSeek(9_000_000, { from: 0, to: 2_000_000 })).toBe(2_000_000);
  });
});

describe('transportRatio', () => {
  it('バーの中の位置', () => {
    expect(transportRatio(transport, 1_250_000)).toBe(0.25);
    expect(transportRatio(transport, 0)).toBe(0);
    expect(transportRatio({ from: 1, to: 1 }, 1)).toBe(0);
  });
});

describe('transportLabel', () => {
  it('録画は先頭からの時間と長さ', () => {
    expect(transportLabel({ from: 0, to: 3_600_000 }, 90_000, false)).toBe('0:01:30 / 1:00:00');
  });
});

describe('nextCommand', () => {
  it('開いたあとの操作だけを動かす', () => {
    const command = { seq: 5, action: 'pause' as const };
    expect(nextCommand(4, command)).toBe(command);
    expect(nextCommand(5, command)).toBeUndefined();
    expect(nextCommand(5, undefined)).toBeUndefined();
  });
});

describe('seekSettled', () => {
  const pending = { wall: 1_500_000, at: 10_000 };

  it('TV が行き先の近くにいると報告したら、TV の報告に戻す', () => {
    expect(seekSettled(pending, { ...transport, wall: 1_502_000 }, 11_000, 11_000)).toBe(true);
  });

  it('送る前の報告や、まだ動いていない報告では戻さない', () => {
    expect(seekSettled(pending, { ...transport, wall: 1_502_000 }, 9_000, 11_000)).toBe(false);
    expect(seekSettled(pending, { ...transport, wall: 1_100_000 }, 11_000, 11_000)).toBe(false);
  });

  it('送ったあとに届いても、送る前に読んだ位置では戻さない（10 秒戻るの直後の報告など）', () => {
    expect(seekSettled(pending, { ...transport, wall: 1_504_000, age: 3000 }, 11_000, 11_000)).toBe(
      false,
    );
  });

  it('待ちすぎたら TV の報告に戻す', () => {
    expect(seekSettled(pending, undefined, 0, 19_000)).toBe(true);
  });
});

describe('transportBar', () => {
  it('再生位置と再生できる区間をバーの中の位置にする', () => {
    const bar = transportBar(transport, 1_500_000, true, 1_900_000);
    expect(bar.position).toBe(0.5);
    expect(bar.ranges).toEqual([
      { from: 0, to: 0.2 },
      { from: 0.4, to: 0.8 },
    ]);
    expect(bar.maxSeekable).toBeCloseTo(0.9);
    expect(bar.wallAt(0.25)).toBe(1_250_000);
  });

  it('録画は最後まで動かせ、区間の報告がなければ全体を再生できるとする', () => {
    const bar = transportBar({ from: 0, to: 1000 }, 250, false, 0);
    expect(bar.maxSeekable).toBe(1);
    expect(bar.ranges).toEqual([{ from: 0, to: 1 }]);
  });
});

describe('seekTarget', () => {
  it('再生バーで選んだ小数の時刻を、動ける位置の整数にする', () => {
    expect(seekTarget(1_500_000.4, transport)).toBe(1_500_000);
    expect(seekTarget(1_250_000.7, transport)).toBe(1_200_000);
    expect(Number.isInteger(seekTarget(1_000_000 + 0.37 * 1_000_000, transport))).toBe(true);
  });
});

describe('transportCm', () => {
  const t = { from: 0, to: 1000 };
  it('バーの中の比にし、外に出たものは捨てる', () => {
    expect(
      transportCm(
        t,
        [
          { from: 100, to: 200 },
          { from: 2000, to: 3000 },
        ],
        false,
        0,
      ),
    ).toEqual([{ from: 0.1, to: 0.2 }]);
  });
  it('ライブは now より先を切り詰める', () => {
    expect(
      transportCm(
        t,
        [
          { from: 100, to: 600 },
          { from: 700, to: 800 },
        ],
        true,
        500,
      ),
    ).toEqual([{ from: 0.1, to: 0.5 }]);
  });
  it('CM の区間がなければ undefined', () => {
    expect(transportCm(t, undefined, false, 0)).toBeUndefined();
  });
});

describe('transportCmSkip', () => {
  const cm = [{ from: 100_000, to: 200_000 }];
  it('録画は CM の終わりへ飛ぶ', () => {
    const t = { to: 1_000_000 };
    expect(transportCmSkip(t, cm, 150_000, { live: false, atLive: false, now: 0 })).toBe(200_000);
  });
  it('CM の外や、終わりまで 2 秒もないときは出さない', () => {
    const t = { to: 1_000_000 };
    expect(transportCmSkip(t, cm, 50_000, { live: false, atLive: false, now: 0 })).toBeUndefined();
    expect(transportCmSkip(t, cm, 199_000, { live: false, atLive: false, now: 0 })).toBeUndefined();
  });
  it('録画の終わりより先へは飛ばない', () => {
    expect(
      transportCmSkip({ to: 180_000 }, cm, 150_000, { live: false, atLive: false, now: 0 }),
    ).toBeUndefined();
  });
  it('ライブの最新にいるときは出さない', () => {
    const t = { to: 1_000_000 };
    expect(
      transportCmSkip(t, cm, 150_000, { live: true, atLive: true, now: 300_000 }),
    ).toBeUndefined();
  });
  it('ライブは受けた区間と now の先へは飛ばない', () => {
    const t = { to: 1_000_000, ranges: [[0, 300_000]] as [number, number][] };
    expect(transportCmSkip(t, cm, 150_000, { live: true, atLive: false, now: 400_000 })).toBe(
      200_000,
    );
    expect(
      transportCmSkip(t, cm, 150_000, { live: true, atLive: false, now: 190_000 }),
    ).toBeUndefined();
    expect(
      transportCmSkip({ to: 1_000_000, ranges: [[0, 180_000]] }, cm, 150_000, {
        live: true,
        atLive: false,
        now: 400_000,
      }),
    ).toBeUndefined();
  });
});
