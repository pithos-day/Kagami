import { describe, expect, it } from 'vitest';
import {
  availableRanges,
  formatProgramTime,
  isAtLiveEdge,
  isPlayingRecording,
  liveAvailableRanges,
  liveBarRange,
  liveTimeLabel,
  mediaTimeAt,
  programAt,
  programBoundaries,
  rangesFrom,
  recordedBarSpan,
  recordedRanges,
  resolveLiveSeek,
  resolveLiveSeekBy,
  skipGap,
  timedFragments,
  wallTimeAt,
} from './timeline.ts';

// 8:00:00 から 3 本見て、8:05:00 から 2 本見た（再生位置はつながっている）
const T = Date.UTC(2026, 11, 4, 8);
const fragments = timedFragments([
  { start: 0, duration: 2, programDateTime: T },
  { start: 2, duration: 2, programDateTime: null },
  { start: 4, duration: 2, programDateTime: null },
  { start: 6, duration: 2, programDateTime: T + 300_000 },
  { start: 8, duration: 2, programDateTime: null },
]);

describe('timeline', () => {
  it('見た区間をまとめる', () => {
    expect(availableRanges(fragments)).toEqual([
      { from: T, to: T + 6000 },
      { from: T + 300_000, to: T + 304_000 },
    ]);
  });

  it('放送時刻と再生位置を変換する', () => {
    expect(mediaTimeAt(fragments, T + 3000)).toBe(3);
    expect(mediaTimeAt(fragments, T + 301_000)).toBe(7);
    // 見ていない区間は、次に見た区間の先頭へ
    expect(mediaTimeAt(fragments, T + 100_000)).toBe(6);
    expect(wallTimeAt(fragments, 3)).toBe(T + 3000);
    expect(wallTimeAt(fragments, 7)).toBe(T + 301_000);
  });
});

describe('resolveLiveSeek', () => {
  // 録画は 7:59:50 から（番組の少し前から録っている）。いまは 8:05:10
  const now = T + 310_000;
  const from = T - 10_000;
  const base = { now, fragments, seekableEnd: 10 };

  it('受信した区間ならその中で動く', () => {
    expect(resolveLiveSeek({ ...base, wall: T + 3000, recording: { from } })).toEqual({
      kind: 'media',
      time: 3,
    });
  });

  it('受信していない区間は録画から再生する', () => {
    expect(resolveLiveSeek({ ...base, wall: T + 60_000, recording: { from } })).toEqual({
      kind: 'recording',
      position: 70,
    });
    // 見始める前
    expect(resolveLiveSeek({ ...base, wall: T - 5000, recording: { from } })).toEqual({
      kind: 'recording',
      position: 5,
    });
  });

  it('録画がなければ、次に受信した区間の先頭へ動く', () => {
    expect(resolveLiveSeek({ ...base, wall: T + 60_000 })).toEqual({ kind: 'media', time: 6 });
  });

  it('最後に受信したところより先は、録画があっても最新にする', () => {
    expect(resolveLiveSeek({ ...base, wall: T + 305_000, recording: { from } })).toEqual({
      kind: 'media',
      time: 10,
    });
  });

  it('録画から再生しているときは、変換済みならその中で動き、それ以外は変換し直す', () => {
    // 録画の 100 秒目から変換していて、40 秒ぶん変換済み
    const recording = { from, offset: 100 };
    const chase = { ...base, seekableEnd: 40, recording };
    expect(resolveLiveSeek({ ...chase, wall: from + 120_000 })).toEqual({
      kind: 'media',
      time: 20,
    });
    expect(resolveLiveSeek({ ...chase, wall: from + 50_000 })).toEqual({
      kind: 'recording',
      position: 50,
    });
    expect(resolveLiveSeek({ ...chase, wall: from + 200_000 })).toEqual({
      kind: 'recording',
      position: 200,
    });
  });

  it('録画から再生しているときに最新の近くへ動いたら、ライブに戻る', () => {
    expect(resolveLiveSeek({ ...base, wall: now - 5000, recording: { from, offset: 0 } })).toEqual({
      kind: 'live',
    });
  });
});

describe('programAt / programBoundaries', () => {
  const programs = [
    { startAt: T, endAt: T + 1_800_000, name: 'A' },
    { startAt: T + 1_800_000, endAt: T + 3_600_000, name: 'B' },
    { startAt: T - 1_800_000, endAt: T, name: '前' },
  ];

  it('その時刻の番組', () => {
    expect(programAt(programs, T + 1_799_999)?.name).toBe('A');
    expect(programAt(programs, T + 1_800_000)?.name).toBe('B');
    expect(programAt(programs, T + 3_600_000)).toBeUndefined();
  });

  it('範囲の中の切れ目だけを時刻順に返す', () => {
    expect(programBoundaries(programs, T - 60_000, T + 3_600_000)).toEqual([T, T + 1_800_000]);
    expect(programBoundaries(programs, T, T + 3_600_000)).toEqual([T + 1_800_000]);
  });
});

describe('liveBarRange', () => {
  // 番組は 8:00〜8:30、いまは 8:10
  const base = { programStart: T, programEnd: T + 1_800_000, now: T + 600_000 };

  it('番組の開始より前に戻れなければ、番組の開始〜終わり', () => {
    expect(liveBarRange(base)).toEqual({ from: T, to: T + 1_800_000 });
    expect(liveBarRange({ ...base, earliest: T + 60_000 })).toEqual({ from: T, to: T + 1_800_000 });
  });

  it('番組の開始より前に戻れるなら、その分だけ左へ伸ばす', () => {
    expect(liveBarRange({ ...base, earliest: T - 3_600_000 })).toEqual({
      from: T - 3_600_000,
      to: T + 1_800_000,
    });
  });

  it('番組の開始より前を出さない設定なら、伸ばさない', () => {
    expect(liveBarRange({ ...base, earliest: T - 3_600_000, beforeProgram: false })).toEqual({
      from: T,
      to: T + 1_800_000,
    });
  });

  it('伸ばすのは 3 時間前まで', () => {
    expect(liveBarRange({ ...base, earliest: T - 5 * 3_600_000 }).from).toBe(
      T + 600_000 - 3 * 3_600_000,
    );
  });

  it('番組が分からなければ、いまから 3 時間前まで', () => {
    expect(liveBarRange({ now: T })).toEqual({ from: T - 3 * 3_600_000, to: T });
  });
});

describe('formatProgramTime', () => {
  it('番組の開始からの時間を時:分:秒で出す', () => {
    expect(formatProgramTime(0)).toBe('0:00:00');
    expect(formatProgramTime(754.9)).toBe('0:12:34');
    expect(formatProgramTime(3600 * 2 + 5)).toBe('2:00:05');
  });

  it('開始より前はマイナスにする（1 秒に満たなければ付けない）', () => {
    expect(formatProgramTime(-300)).toBe('-0:05:00');
    expect(formatProgramTime(-0.4)).toBe('0:00:00');
  });
});

describe('liveTimeLabel', () => {
  const programStart = Date.parse('2026-12-06T21:00:00+09:00');
  const programs = [
    { startAt: programStart - 3600_000, endAt: programStart, name: 'ひとつ前の番組' },
    { startAt: programStart, endAt: programStart + 3600_000, name: '放送中の番組' },
  ];

  it('放送中の番組の中は、開始からの時間にする', () => {
    expect(liveTimeLabel({ wall: programStart + 90_000, programStart, programs })).toBe('0:01:30');
  });

  it('前の番組はマイナスの時間と番組名にする', () => {
    expect(liveTimeLabel({ wall: programStart - 600_000, programStart, programs })).toBe(
      '-0:10:00 ひとつ前の番組',
    );
    expect(
      liveTimeLabel({ wall: programStart - 600_000, programStart, programs, withName: false }),
    ).toBe('-0:10:00');
  });

  it('番組が分からなければ undefined', () => {
    expect(liveTimeLabel({ wall: programStart, programs })).toBeUndefined();
  });
});

describe('resolveLiveSeekBy', () => {
  // resolveLiveSeek と同じ状況。録画は 7:59:50 から、いまは 8:05:10
  const now = T + 310_000;
  const from = T - 10_000;
  const base = { now, fragments, seekableEnd: 10 };

  it('受信していない区間へ戻るときは録画から再生する', () => {
    // 8:05:00 から 10 秒戻ると、受信していない 8:04:50
    expect(
      resolveLiveSeekBy({ ...base, wall: T + 300_000, seconds: -10, recording: { from } }),
    ).toEqual({ kind: 'recording', position: 300 });
  });

  it('受信した区間の中へ動くときは、再生位置のまま動くので undefined', () => {
    expect(
      resolveLiveSeekBy({ ...base, wall: T + 302_000, seconds: -1, recording: { from } }),
    ).toBeUndefined();
  });

  it('録画がないか、いまの放送時刻が分からなければ undefined', () => {
    expect(resolveLiveSeekBy({ ...base, wall: T + 300_000, seconds: -10 })).toBeUndefined();
    expect(
      resolveLiveSeekBy({ ...base, wall: undefined, seconds: -10, recording: { from } }),
    ).toBeUndefined();
  });

  it('録画から再生しているときは、変換済みの範囲の中でも放送時刻で動く', () => {
    const recording = { from, offset: 100 };
    expect(
      resolveLiveSeekBy({ ...base, seekableEnd: 40, wall: from + 110_000, seconds: 10, recording }),
    ).toEqual({ kind: 'media', time: 20 });
  });

  it('最新より先へは動かない（最新の近くならライブに戻る）', () => {
    expect(
      resolveLiveSeekBy({ ...base, wall: now - 5000, seconds: 60, recording: { from, offset: 0 } }),
    ).toEqual({ kind: 'live' });
  });
});

describe('isAtLiveEdge', () => {
  const now = T + 310_000;
  const behind = { wall: now - 60_000, now, currentTime: 10, edge: 30 };

  it('最新から 15 秒以内ならライブ', () => {
    expect(isAtLiveEdge({ ...behind, wall: now - 14_000 })).toBe(true);
    expect(isAtLiveEdge(behind)).toBe(false);
  });

  it('再生位置がライブの先頭から 3 秒以内ならライブ', () => {
    expect(isAtLiveEdge({ ...behind, currentTime: 27 })).toBe(true);
    expect(isAtLiveEdge({ ...behind, currentTime: 26.9 })).toBe(false);
  });

  it('放送時刻が分からなければライブとみなす', () => {
    expect(isAtLiveEdge({ ...behind, wall: undefined })).toBe(true);
  });
});

describe('isPlayingRecording', () => {
  it('offset があるときだけ録画から再生している', () => {
    expect(isPlayingRecording({ from: T, offset: 0 })).toBe(true);
    expect(isPlayingRecording({ from: T })).toBe(false);
    expect(isPlayingRecording(undefined)).toBe(false);
  });
});

describe('liveAvailableRanges', () => {
  const fragments = [
    { start: 0, duration: 2, at: 10_000 },
    { start: 2, duration: 2, at: 12_000 },
  ];

  it('受信した区間に、録画の先頭からいままでを足す', () => {
    expect(liveAvailableRanges(fragments, undefined, 20_000)).toEqual([
      { from: 10_000, to: 14_000 },
    ]);
    expect(liveAvailableRanges(fragments, { from: 1_000 }, 20_000)).toEqual([
      { from: 10_000, to: 14_000 },
      { from: 1_000, to: 20_000 },
    ]);
  });

  it('録画から再生しているときは録画の全体だけ', () => {
    expect(liveAvailableRanges(fragments, { from: 1_000, offset: 30 }, 20_000)).toEqual([
      { from: 1_000, to: 20_000 },
    ]);
  });
});

describe('rangesFrom', () => {
  it('from より前を切り、from より前で終わる区間は捨てる', () => {
    expect(
      rangesFrom(
        [
          { from: T - 2000, to: T - 1000 },
          { from: T - 500, to: T + 500 },
          { from: T + 1000, to: T + 2000 },
        ],
        T,
      ),
    ).toEqual([
      { from: T, to: T + 500 },
      { from: T + 1000, to: T + 2000 },
    ]);
  });
});

describe('recordedBarSpan', () => {
  // 30 分（1800 秒）の番組
  const program = (start: number) => ({ start, duration: 1800 });

  it('番組の 3 分後から録った録画は、番組の開始までバーを伸ばす', () => {
    expect(recordedBarSpan(1620, program(-180), true)).toEqual({ from: -180, to: 1620 });
  });

  it('途中で止まった録画は、番組の終わりまで伸ばす', () => {
    expect(recordedBarSpan(600, program(-180), true)).toEqual({ from: -180, to: 1620 });
  });

  it('番組を通して録った録画は、ファイルの全体（前後の余りも含む）', () => {
    expect(recordedBarSpan(1810, program(5), true)).toEqual({ from: 0, to: 1810 });
  });

  it('出さない設定や、番組が分からなければファイルの全体', () => {
    expect(recordedBarSpan(1620, program(-180), false)).toEqual({ from: 0, to: 1620 });
    expect(recordedBarSpan(1620, undefined, true)).toEqual({ from: 0, to: 1620 });
  });
});

describe('recordedRanges', () => {
  it('黒で埋めた区間を除いた、再生できる区間', () => {
    expect(
      recordedRanges(362, [
        { from: 16, to: 143 },
        { from: 4, to: 8 },
      ]),
    ).toEqual([
      { from: 0, to: 4 },
      { from: 8, to: 16 },
      { from: 143, to: 362 },
    ]);
  });

  it('黒がなければファイルの全体', () => {
    expect(recordedRanges(100, undefined)).toEqual([{ from: 0, to: 100 }]);
    expect(recordedRanges(100, [])).toEqual([{ from: 0, to: 100 }]);
  });
});

describe('skipGap', () => {
  const gaps = [{ from: 16, to: 143 }];
  it('黒の中なら次の録れている部分の先頭へ', () => {
    expect(skipGap(50, gaps)).toBe(143);
    expect(skipGap(16, gaps)).toBe(143);
  });
  it('録れている部分ならそのまま', () => {
    expect(skipGap(10, gaps)).toBe(10);
    expect(skipGap(143, gaps)).toBe(143);
    expect(skipGap(50, undefined)).toBe(50);
  });
});
