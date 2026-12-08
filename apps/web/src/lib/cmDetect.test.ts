import { describe, expect, it } from 'vitest';
import {
  type CmComment,
  chainBoundaries,
  cmBoundaries,
  commentDips,
  detectCm,
  mergeSpans,
} from './cmDetect.ts';

/** t 秒を真ん中にした 1 秒の無音 */
const silence = (t: number) => [t - 0.5, t + 0.5] as const;

describe('cmBoundaries', () => {
  it('短すぎる・長すぎる無音は切れ目にしない', () => {
    const signals = {
      silences: [
        [0, 0.1],
        [10, 11],
        [20, 25],
      ] as const,
      cuts: [],
    };
    expect(cmBoundaries(signals, false)).toEqual([10.5]);
  });

  it('requireCut なら、近くで映像が切り替わった無音だけを使う', () => {
    const signals = { silences: [silence(100), silence(115)], cuts: [100.3, 120] };
    expect(cmBoundaries(signals, true)).toEqual([100]);
  });

  it('近くにシーンチェンジが 1 つもない（映像を読めなかった）ところは問わない', () => {
    const signals = { silences: [silence(100), silence(500)], cuts: [101.4] };
    expect(cmBoundaries(signals, true)).toEqual([500]);
  });
});

describe('chainBoundaries', () => {
  it('15 秒の倍数の間隔で 3 つ以上続く切れ目を CM にする', () => {
    // 実際の録画（孤独のグルメ）の切れ目。間に CM の中の短い無音（224.5）が入る
    const boundaries = [
      36.2, 51.2, 66.2, 81.2, 96.2, 111.2, 126.2, 141.2, 171.2, 186.2, 201.2, 216, 224.5, 231.2,
      351.7,
    ];
    expect(chainBoundaries(boundaries)).toEqual([{ from: 36.2, to: 231.2 }]);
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

/** from〜to 秒に、1 秒あたり perSecond 個のコメント */
const steady = (from: number, to: number, perSecond: number): CmComment[] => {
  const out: CmComment[] = [];
  for (let t = from; t < to; t += 1 / perSecond) out.push({ at: t, text: 'w' });
  return out;
};

describe('commentDips', () => {
  it('コメントが少なければ見分けない', () => {
    expect(commentDips(steady(0, 50, 1), { from: 0, to: 600 })).toEqual({
      unavailable: 'noComments',
    });
  });

  it('勢いが周りより落ちた区間を、コメントの遅れの分だけ前にずらして CM にする', () => {
    const comments = [...steady(0, 600, 1), ...steady(660, 1200, 1)];
    const result = commentDips(comments, { from: 0, to: 1200 });
    if (!('ranges' in result)) throw new Error('見分けられない');
    expect(result.ranges).toHaveLength(1);
    const [dip] = result.ranges;
    // 600〜660 秒にコメントがない。勢いは 30 秒の幅でならすので、端は少し内側になる
    expect(dip.from).toBeGreaterThanOrEqual(600 - 8);
    expect(dip.from).toBeLessThanOrEqual(615);
    expect(dip.to).toBeGreaterThanOrEqual(640);
    expect(dip.to).toBeLessThanOrEqual(660);
  });

  it('長さの cm や CMYK は「CM」と数えない', () => {
    const comments = [
      ...steady(0, 600, 1),
      { at: 200, text: '身長170cm' },
      { at: 250, text: '170CM' },
      { at: 300, text: 'CMYK' },
    ];
    expect(commentDips(comments, { from: 0, to: 600 })).toEqual({ ranges: [] });
  });

  it('「CM」と書くコメントの前を CM にする', () => {
    const comments = [...steady(0, 600, 1), { at: 300, text: 'CMなげえ' }];
    expect(commentDips(comments, { from: 0, to: 600 })).toEqual({
      ranges: [{ from: 285, to: 300 }],
    });
  });
});

describe('detectCm', () => {
  const signals = {
    silences: [100, 115, 130, 145, 400, 415, 430].map(silence),
    cuts: [100, 115, 130, 145, 400, 415, 430],
  };

  it('silence と silenceCut は無音から決める', () => {
    const span = { from: 0, to: 600 };
    expect(detectCm('silence', { signals, span })).toEqual({
      ranges: [
        { from: 100, to: 145 },
        { from: 400, to: 430 },
      ],
    });
    expect(detectCm('silenceCut', { signals, span })).toEqual(
      detectCm('silence', { signals, span }),
    );
  });

  it('combined はコメントの勢いも落ちている CM だけを残す', () => {
    // 100〜145 秒（コメントの遅れで 108〜153 秒）だけコメントがない
    const comments = [...steady(0, 108, 1), ...steady(153, 600, 1)];
    expect(detectCm('combined', { signals, comments, span: { from: 0, to: 600 } })).toEqual({
      ranges: [{ from: 100, to: 145 }],
    });
  });

  it('combined はコメントがなければ見分けない', () => {
    expect(detectCm('combined', { signals, span: { from: 0, to: 600 } })).toEqual({
      unavailable: 'noComments',
    });
  });
});
