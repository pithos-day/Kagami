import { describe, expect, it } from 'vitest';
import {
  chainBoundaries,
  cmBoundaries,
  detectCm,
  extendSpans,
  mergeSpans,
  type Span,
} from './cmDetect.ts';

/** t 秒を真ん中にした d 秒の無音 */
const silence = (t: number, d = 1) => [t - d / 2, t + d / 2] as const;

describe('cmBoundaries', () => {
  it('短すぎる・長すぎる無音は切れ目にしない', () => {
    const signals = {
      silences: [
        [0, 0.1],
        [10, 11],
        [20, 25],
      ] as const,
    };
    expect(cmBoundaries(signals)).toEqual([10.5]);
  });

  it('minDuration より短い無音は使わない', () => {
    const signals = { silences: [silence(10, 0.5), silence(20, 1)] };
    expect(cmBoundaries(signals, 0.8)).toEqual([20]);
  });
});

describe('chainBoundaries', () => {
  it('15 秒の倍数の間隔で 3 つ以上続く切れ目を CM にする。間隔の合わない切れ目は飛ばす', () => {
    expect(chainBoundaries([36.2, 51.2, 66.2, 81.2, 140, 141.2, 171.2, 231.2, 351.7])).toEqual([
      { from: 36.2, to: 231.2 },
    ]);
  });

  it('2 つだけの切れ目や、間隔の合わない切れ目は CM にしない', () => {
    expect(chainBoundaries([100, 115, 200, 207, 300])).toEqual([]);
  });

  it('15 秒の 4 倍より離れたらつなげない', () => {
    expect(chainBoundaries([0, 15, 30, 120, 135, 150])).toEqual([
      { from: 0, to: 30 },
      { from: 120, to: 150 },
    ]);
  });
});

describe('extendSpans', () => {
  const span = { from: 0, to: 3000 };

  it('前後 130 秒以内の長い無音まで、たどれるだけ広げる', () => {
    // 900 秒からの CM の前に、番宣の入りの 780・785・790 秒と 800 秒の無音
    expect(extendSpans([{ from: 900, to: 1000 }], [500, 780, 785, 790, 800, 1100], span)).toEqual([
      { from: 780, to: 1100 },
    ]);
  });

  it('130 秒より離れた長い無音までは広げない', () => {
    expect(extendSpans([{ from: 900, to: 1000 }], [760, 1140], span)).toEqual([
      { from: 900, to: 1000 },
    ]);
  });

  it('端から 30 秒以内なら端まで広げる', () => {
    expect(
      extendSpans(
        [
          { from: 6, to: 200 },
          { from: 2800, to: 2980 },
        ],
        [],
        span,
      ),
    ).toEqual([
      { from: 0, to: 200 },
      { from: 2800, to: 3000 },
    ]);
  });
});

describe('mergeSpans', () => {
  it('重なる区間をつなげる', () => {
    expect(
      mergeSpans([
        { from: 10, to: 20 },
        { from: 0, to: 5 },
        { from: 20.5, to: 30 },
      ]),
    ).toEqual([
      { from: 0, to: 5 },
      { from: 10, to: 30 },
    ]);
  });
});

describe('detectCm', () => {
  // 実際の録画（孤独のグルメ、40 分）の 0.3 秒以上の無音（-50dB 以下）。
  // 実際の CM は 0:00〜3:51、13:04〜17:28、29:06〜33:41
  const silences: (readonly [number, number])[] = [
    [5.69, 6.61],
    [10.61, 11.69],
    [15.65, 16.69],
    [20.66, 21.7],
    [35.64, 36.69],
    [50.62, 51.69],
    [65.69, 66.67],
    [80.67, 81.69],
    [95.66, 96.81],
    [110.67, 111.77],
    [125.66, 126.71],
    [140.69, 141.7],
    [170.67, 171.68],
    [185.67, 186.73],
    [200.7, 201.67],
    [215.39, 216.69],
    [230.69, 231.66],
    [351.91, 352.39],
    [783.46, 784.69],
    [788.62, 789.69],
    [793.63, 794.7],
    [798.19, 798.6],
    [804.64, 805.75],
    [843.53, 843.92],
    [853.24, 853.87],
    [913.73, 914.68],
    [928.62, 929.7],
    [943.53, 944.7],
    [958.58, 959.75],
    [973.69, 974.68],
    [988.65, 989.72],
    [1003.69, 1004.68],
    [1018.67, 1019.72],
    [1033.66, 1034.68],
    [1048.68, 1049.62],
    [1745.58, 1746.68],
    [1750.36, 1751.69],
    [1870.65, 1871.68],
    [1885.57, 1886.7],
    [1900.67, 1901.73],
    [1915.57, 1916.69],
    [1930.59, 1931.67],
    [1945.65, 1946.7],
    [1960.67, 1961.7],
    [1975.7, 1976.69],
    [1990.64, 1991.71],
    [2005.69, 2006.68],
    [2020.67, 2021.62],
  ];
  const span = { from: 0, to: 2406 };
  const rounded = (spans: Span[]) =>
    spans.map((s) => ({ from: Math.round(s.from), to: Math.round(s.to) }));

  it('silence（A）は 15 秒おきの切れ目だけなので、CM の入りの番宣と録画の先頭を取りこぼす', () => {
    expect(rounded(detectCm('silence', { silences }, span))).toEqual([
      { from: 6, to: 231 },
      { from: 914, to: 1049 },
      { from: 1871, to: 2021 },
    ]);
  });

  it('extended（B）は実際の CM の範囲と 1 秒以内で合う', () => {
    expect(rounded(detectCm('extended', { silences }, span))).toEqual([
      { from: 0, to: 231 },
      { from: 784, to: 1049 },
      { from: 1746, to: 2021 },
    ]);
  });
});
