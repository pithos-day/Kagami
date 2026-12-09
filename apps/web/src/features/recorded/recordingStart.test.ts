import { describe, expect, it } from 'vitest';
import { fileStartAt, recordingStartAt, startedLate } from './recordingStart.ts';

const start = Date.parse('2026-12-04T15:10:00+09:00');
const end = Date.parse('2026-12-04T16:00:00+09:00');

describe('recordingStartAt', () => {
  it('番組を通して録ったなら、番組の開始時刻', () => {
    expect(recordingStartAt(start, end, 3006.9)).toBe(start);
    expect(recordingStartAt(start, end, undefined)).toBe(start);
  });

  it('途中から録ったなら、番組の終わりから長さを引く', () => {
    expect(recordingStartAt(start, end, 1200)).toBe(end - 1_200_000);
  });

  it('録画中なら、長さを測った時刻から長さを引く', () => {
    // 15:30 に測って 5 分。番組の開始から録っているなら番組の開始時刻
    const at = start + 1_200_000;
    expect(recordingStartAt(start, end, 300, at)).toBe(at - 300_000);
    expect(recordingStartAt(start, end, 1195, at)).toBe(start);
  });
});

describe('fileStartAt', () => {
  const recorded = { startAt: start, endAt: end };
  const archive = {
    tsVideoFileId: 1,
    encodedVideoFileId: 2,
    tsStartAt: start + 600_000,
    encodedStartAt: start + 300_000,
  };

  it('記録した時刻があれば、再生するファイルの時刻を使う', () => {
    expect(fileStartAt(recorded, 1, archive, 1200)).toBe(start + 600_000);
    expect(fileStartAt(recorded, 2, archive, 1500)).toBe(start + 300_000);
  });

  it('途中から始まって途中で止まった録画も、記録した時刻なら合う', () => {
    // 15:20 から 20 分だけ録れた（終わりから引くと 15:40 になってしまう）
    expect(fileStartAt(recorded, 1, archive, 1200)).not.toBe(end - 1_200_000);
  });

  it('記録がなければ見積もる', () => {
    expect(fileStartAt(recorded, 3, archive, 1200)).toBe(end - 1_200_000);
    expect(fileStartAt(recorded, 1, { tsVideoFileId: 1 }, 1200)).toBe(end - 1_200_000);
    expect(fileStartAt(recorded, 1, undefined, 3006.9)).toBe(start);
  });
});

describe('startedLate', () => {
  it('番組の開始から 1 分以上遅れたら、途中から録った', () => {
    expect(startedLate(start, start + 60_000)).toBe(true);
    expect(startedLate(start, start + 5_000)).toBe(false);
    expect(startedLate(start, start - 5_000)).toBe(false);
  });
});
