import { describe, expect, it } from 'vitest';
// 下の detectCm の録画（孤独のグルメ）の、1 秒ごとの局ロゴと合う度合い（transcoder の cmsignal.LogoScores）
import kodoku from './cmDetect.fixture.json';
import {
  chainBoundaries,
  cmBoundaries,
  detectCm,
  extendSpans,
  logoAbsentRuns,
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

  it('logo（C）はロゴの消えたところなので、CM の範囲は合うが、本編の中でロゴが消えたところも CM にする', () => {
    expect(rounded(detectCm('logo', { silences, logo: kodoku.logo }, span))).toEqual([
      { from: 11, to: 231 },
      { from: 784, to: 1049 },
      { from: 1313, to: 1372 },
      { from: 1629, to: 1660 },
      { from: 1746, to: 2021 },
    ]);
  });

  it('combined（D）は C のうち A と重なるところだけなので、先頭の 6 秒を除いて実際の CM の範囲と 1 秒以内で合う', () => {
    const expected = [
      { from: 6, to: 231 },
      { from: 784, to: 1049 },
      { from: 1746, to: 2021 },
    ];
    expect(rounded(detectCm('combined', { silences, logo: kodoku.logo }, span))).toEqual(expected);
    // E は先頭の 6 秒（前の枠の CM の残り）も CM にし、実際の CM と同じく 0 秒から
    expect(rounded(detectCm('combinedEdges', { silences, logo: kodoku.logo }, span))).toEqual([
      { from: 0, to: 231 },
      ...expected.slice(1),
    ]);
  });

  it('ロゴが見つからなければ（空）、ロゴを使う見分け方は CM を出さない', () => {
    for (const logic of ['logo', 'combined', 'combinedEdges'] as const) {
      expect(detectCm(logic, { silences, logo: [] }, span)).toEqual([]);
      expect(detectCm(logic, { silences }, span)).toEqual([]);
    }
  });
});

/** ロゴがある（1）・ない（0）の度合いを、[秒数, 度合い] の並びから作る */
const logoOf = (...parts: [number, number][]) =>
  parts.flatMap(([seconds, value]) => Array<number>(seconds).fill(value));

/** from 秒から to 秒まで、15 秒おきの CM の切れ目の無音 */
const cmSilences = (from: number, to: number) => {
  const out: (readonly [number, number])[] = [];
  for (let t = from; t <= to; t += 15) out.push(silence(t));
  return out;
};

describe('logoAbsentRuns', () => {
  it('ロゴがない 10 秒以上の区間を返す。5 秒より短いぶれはならす', () => {
    const logo = logoOf([100, 1], [60, 0.1], [2, 1], [100, 1], [8, 0.1], [50, 1]);
    expect(logoAbsentRuns(logo)).toEqual([{ from: 100, to: 160 }]);
  });

  it('ロゴの度合いは録画ごとの大きさに合わせる（上位 25% の半分を下回るところ）', () => {
    const logo = logoOf([100, 0.4], [60, 0.1], [100, 0.4]);
    expect(logoAbsentRuns(logo)).toEqual([{ from: 100, to: 160 }]);
  });
});

describe('combined（D・E）', () => {
  const span = { from: 0, to: 1800 };

  it('ロゴがなくても 15 秒おきの無音がなければ CM にしない（ニュースの VTR など）', () => {
    const logo = logoOf([600, 1], [120, 0], [1080, 1]);
    expect(detectCm('combined', { silences: [], logo }, span)).toEqual([]);
  });

  it('端はロゴの消えた・出た時刻の近くの切れ目に合わせる（番宣も含める）', () => {
    // 600〜720 秒はロゴがなく、630〜690 秒に 15 秒おきの無音がある。602 秒と 718 秒にも切れ目がある
    const logo = logoOf([600, 1], [120, 0], [1080, 1]);
    const silences = [silence(602), ...cmSilences(630, 690), silence(718)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([{ from: 602, to: 718 }]);
  });

  it('ロゴがない区間が長すぎれば、中の 15 秒おきの無音を 1 つずつ CM にする', () => {
    // 600〜1200 秒はロゴがない（番組の中のコーナーなど）。CM は 600〜660 秒と 1140〜1200 秒
    const logo = logoOf([600, 1], [600, 0], [600, 1]);
    const silences = [...cmSilences(600, 660), ...cmSilences(1140, 1200)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([
      { from: 600, to: 660 },
      { from: 1140, to: 1200 },
    ]);
  });

  it('15 秒おきの無音がなくても、ロゴがない区間の両端が 15 秒の倍数だけ離れた切れ目なら CM にする', () => {
    // 600〜720 秒はロゴがなく、両端の切れ目の間は 90 秒と 30 秒の CM で 120 秒
    const logo = logoOf([600, 1], [120, 0], [1080, 1]);
    const silences = [silence(600.5), silence(690.5), silence(720.5)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([{ from: 600.5, to: 720.5 }]);
    // 両端の間が 15 秒の倍数でなければ CM にしない
    const odd = [silence(600.5), silence(690.5), silence(713)];
    expect(detectCm('combined', { silences: odd, logo }, span)).toEqual([]);
  });

  it('ロゴが消えたままでも、15 秒おきの無音の外（提供やオープニング）は CM にしない', () => {
    // 600〜680 秒はロゴがなく、切れ目は 600〜660 秒の 15 秒おきと 680 秒。CM は 600〜660 秒で、660〜680 秒は提供
    const logo = logoOf([600, 1], [80, 0], [1120, 1]);
    const silences = [...cmSilences(600, 660), silence(680)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([{ from: 600, to: 660 }]);
  });

  it('15 秒おきの無音がロゴの消える前から始まっていて、その間ロゴがはっきり出ていなければ CM にする', () => {
    // 600 秒から 15 秒おきの無音。ロゴは 615 秒まで薄く（0.5）、そのあと消える
    const silences = cmSilences(600, 690);
    const faint = logoOf([600, 1], [15, 0.5], [105, 0], [1080, 1]);
    expect(detectCm('combined', { silences, logo: faint }, span)).toEqual([{ from: 600, to: 690 }]);
    // ロゴがはっきり出ていれば、15 秒おきの無音が前からあっても、ロゴが消えたところから
    const clear = logoOf([615, 1], [105, 0], [1080, 1]);
    expect(detectCm('combined', { silences, logo: clear }, span)).toEqual([{ from: 615, to: 690 }]);
  });

  it('CM の終わりの近くで局のウォーターマークが戻っていれば、そこで CM を終える（提供など）', () => {
    // 番組ロゴは 600〜700 秒にない。15 秒おきの無音は 600〜690 秒。局のウォーターマークは 675 秒に戻る
    const logo = logoOf([600, 1], [100, 0], [1100, 1]);
    const silences = cmSilences(600, 690);
    const watermark = logoOf([600, 0.9], [75, 0.02], [1125, 0.9]);
    expect(detectCm('combined', { silences, logo, watermark }, span)).toEqual([
      { from: 600, to: 675 },
    ]);
    // 戻る前にも出たり消えたりしていれば（テロップで隠れる番組）、当てにしない
    const noisy = logoOf([600, 0.9], [65, 0.02], [10, 0.3], [1125, 0.9]);
    expect(detectCm('combined', { silences, logo, watermark: noisy }, span)).toEqual([
      { from: 600, to: 690 },
    ]);
  });

  it('録画の終わりまでロゴが消えていれば、切れ目が 2 つでも 15 秒の倍数だけ離れていれば CM にする', () => {
    // 1740 秒からロゴがなく、切れ目は 1740 秒と 1770 秒（録画の終わりの 1800 秒は切れ目にならない）
    const logo = logoOf([1740, 1], [60, 0]);
    const silences = [silence(1740), silence(1770)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([{ from: 1740, to: 1800 }]);
    // 局のウォーターマークが出ていれば（番組の続き）CM にしない
    const watermark = logoOf([1800, 0.9]);
    expect(detectCm('combined', { silences, logo, watermark }, span)).toEqual([]);
    // 2 つめの切れ目が 15 秒の倍数の位置になければ CM にしない
    const odd = [silence(1740), silence(1763)];
    expect(detectCm('combined', { silences: odd, logo }, span)).toEqual([]);
  });

  it('15 秒より短い間でとぎれた CM はつなげる', () => {
    const logo = logoOf([600, 1], [60, 0], [10, 1], [60, 0], [1070, 1]);
    const silences = [...cmSilences(600, 660), ...cmSilences(670, 730)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([{ from: 600, to: 730 }]);
  });

  it('combinedEdges（E）は、録画の先頭 10 秒以内の切れ目までロゴが消えていれば、前の枠の CM の残りとして足す', () => {
    const logo = logoOf([5, 0], [1795, 1]);
    const silences = [silence(4.5)];
    expect(detectCm('combined', { silences, logo }, span)).toEqual([]);
    expect(detectCm('combinedEdges', { silences, logo }, span)).toEqual([{ from: 0, to: 4.5 }]);
    // 番組の途中から録れた録画の先頭は、前の枠ではない
    expect(detectCm('combinedEdges', { silences, logo }, span, { lateStart: true })).toEqual([]);
  });

  it('combinedEdges（E）は、先頭にロゴが出ているか、切れ目の無音がなければ足さない', () => {
    expect(
      detectCm('combinedEdges', { silences: [silence(4.5)], logo: logoOf([1800, 1]) }, span),
    ).toEqual([]);
    expect(
      detectCm('combinedEdges', { silences: [], logo: logoOf([5, 0], [1795, 1]) }, span),
    ).toEqual([]);
    expect(
      detectCm(
        'combinedEdges',
        { silences: [silence(20)], logo: logoOf([20, 0], [1780, 1]) },
        span,
      ),
    ).toEqual([]);
  });
});
