import { describe, expect, it } from 'vitest';
import {
  beforeAnchor,
  CLIP_TITLE_MAX,
  clipProblem,
  clipSeconds,
  clipWindow,
  coveredBy,
  initialSelection,
  moveEdge,
  moveSelection,
  segmentMediaTime,
  segmentRanges,
  segmentWallTime,
  validClipTitle,
  windowTooShort,
} from './clipRange.ts';

const anchor = 1_000_000;
const window = clipWindow(anchor);

describe('clipWindow', () => {
  it('押した位置から前 3 分', () => {
    expect(window).toEqual({ from: anchor - 180_000, to: anchor });
  });
  it('録画の先頭より前は含めない', () => {
    expect(clipWindow(60_000, 0)).toEqual({ from: 0, to: 60_000 });
  });
});

describe('windowTooShort', () => {
  it('窓が 5 秒より短いとどこも選べない', () => {
    expect(windowTooShort(clipWindow(4_900, 0))).toBe(true);
    expect(windowTooShort(clipWindow(5_000, 0))).toBe(false);
    expect(windowTooShort(window)).toBe(false);
  });
});

describe('initialSelection', () => {
  it('押した位置の直前 30 秒', () => {
    expect(initialSelection(window)).toEqual({ from: anchor - 30_000, to: anchor });
  });
  it('窓が 30 秒より短ければ窓の全部', () => {
    expect(initialSelection({ from: 0, to: 12_000 })).toEqual({ from: 0, to: 12_000 });
  });
  it('見た区間が分かれていれば、押した位置にいちばん近い区間の中に収める', () => {
    const available = [
      { from: anchor - 170_000, to: anchor - 100_000 },
      { from: anchor - 60_000, to: anchor - 20_000 },
    ];
    expect(initialSelection(window, available)).toEqual({
      from: anchor - 50_000,
      to: anchor - 20_000,
    });
  });
  it('見た区間が窓の中になければ窓で決める', () => {
    expect(initialSelection(window, [{ from: 0, to: 1000 }])).toEqual({
      from: anchor - 30_000,
      to: anchor,
    });
  });
});

describe('moveEdge', () => {
  const selection = { from: anchor - 30_000, to: anchor };
  it('始まりを動かす（0.1 秒に丸める）', () => {
    expect(moveEdge(selection, 'from', anchor - 40_049, window)).toEqual({
      from: anchor - 40_000,
      to: anchor,
    });
  });
  it('60 秒より長くはしない', () => {
    expect(moveEdge(selection, 'from', anchor - 120_000, window).from).toBe(anchor - 60_000);
  });
  it('5 秒より短くはしない', () => {
    expect(moveEdge(selection, 'from', anchor - 1000, window).from).toBe(anchor - 5000);
    expect(moveEdge(selection, 'to', anchor - 29_000, window).to).toBe(anchor - 25_000);
  });
  it('窓の外には出さない', () => {
    expect(moveEdge(selection, 'to', anchor + 10_000, window).to).toBe(anchor);
    const early = { from: window.from + 10_000, to: window.from + 20_000 };
    expect(moveEdge(early, 'from', window.from - 10_000, window).from).toBe(window.from);
  });
});

describe('moveSelection', () => {
  const selection = { from: anchor - 30_000, to: anchor - 10_000 };
  it('長さを保って動かす', () => {
    expect(moveSelection(selection, -5000, window)).toEqual({
      from: anchor - 35_000,
      to: anchor - 15_000,
    });
  });
  it('窓の端で止める', () => {
    expect(moveSelection(selection, 60_000, window)).toEqual({ from: anchor - 20_000, to: anchor });
    expect(moveSelection(selection, -500_000, window)).toEqual({
      from: window.from,
      to: window.from + 20_000,
    });
  });
});

describe('segmentRanges と再生位置', () => {
  const segments = [
    { at: 10_000, duration: 2 },
    { at: 12_000, duration: 2 },
    { at: 30_000, duration: 2, gap: true },
  ];
  it('途切れたところで区間を分ける', () => {
    expect(segmentRanges(segments)).toEqual([
      { from: 10_000, to: 14_000 },
      { from: 30_000, to: 32_000 },
    ]);
  });
  it('放送時刻と再生位置を行き来する（途切れた区間は詰まる）', () => {
    expect(segmentMediaTime(segments, 13_000)).toBe(3);
    expect(segmentMediaTime(segments, 31_000)).toBe(5);
    // 見ていない時刻は次の区間の先頭
    expect(segmentMediaTime(segments, 20_000)).toBe(4);
    expect(segmentWallTime(segments, 3)).toBe(13_000);
    expect(segmentWallTime(segments, 5)).toBe(31_000);
    expect(segmentWallTime(segments, 99)).toBe(32_000);
    expect(segmentWallTime([], 1)).toBeUndefined();
  });
  it('区間に途切れずに収まっているか', () => {
    const ranges = segmentRanges(segments);
    expect(coveredBy(ranges, { from: 10_000, to: 14_000 })).toBe(true);
    // 端の 0.5 秒のずれは見逃す
    expect(coveredBy(ranges, { from: 9_600, to: 14_400 })).toBe(true);
    expect(coveredBy(ranges, { from: 12_000, to: 31_000 })).toBe(false);
  });
});

describe('clipProblem', () => {
  const base = { window, title: 'いい場面', available: [window] };
  it('作れる', () => {
    expect(
      clipProblem({ ...base, selection: { from: anchor - 5000, to: anchor } }),
    ).toBeUndefined();
    expect(
      clipProblem({ ...base, selection: { from: anchor - 60_000, to: anchor } }),
    ).toBeUndefined();
  });
  it('短すぎる・長すぎる・窓の外', () => {
    expect(clipProblem({ ...base, selection: { from: anchor - 4000, to: anchor } })).toBe('short');
    expect(clipProblem({ ...base, selection: { from: anchor - 61_000, to: anchor } })).toBe('long');
    expect(clipProblem({ ...base, selection: { from: anchor, to: anchor + 10_000 } })).toBe(
      'outside',
    );
  });
  it('見ていない区間を含む', () => {
    expect(
      clipProblem({
        ...base,
        available: [{ from: anchor - 20_000, to: anchor }],
        selection: { from: anchor - 30_000, to: anchor },
      }),
    ).toBe('unavailable');
  });
  it('見た区間がまだ分からなければ判定しない', () => {
    expect(
      clipProblem({
        ...base,
        available: undefined,
        selection: { from: anchor - 30_000, to: anchor },
      }),
    ).toBeUndefined();
  });
  it('タイトルがない', () => {
    expect(
      clipProblem({ ...base, title: '  ', selection: { from: anchor - 30_000, to: anchor } }),
    ).toBe('title');
  });
});

describe('validClipTitle', () => {
  it('前後の空白を除いて 1〜100 文字で、改行なし', () => {
    expect(validClipTitle('a')).toBe(true);
    expect(validClipTitle('あ'.repeat(CLIP_TITLE_MAX))).toBe(true);
    expect(validClipTitle('あ'.repeat(CLIP_TITLE_MAX + 1))).toBe(false);
    expect(validClipTitle(' \t ')).toBe(false);
    expect(validClipTitle('a\nb')).toBe(false);
  });
});

describe('表示', () => {
  it('長さと、押した位置からどれだけ前か', () => {
    expect(clipSeconds(12_345)).toBe('12.3');
    expect(clipSeconds(5000)).toBe('5.0');
    expect(beforeAnchor(anchor - 83_400, anchor)).toBe('-1:23.4');
    expect(beforeAnchor(anchor, anchor)).toBe('-0:00.0');
  });
});
