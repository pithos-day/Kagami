import { describe, expect, it } from 'vitest';
import { detectLiveCm, hasLiveLogo, type LiveScores, seriesFor } from './liveCm.ts';

/** 放送時刻の基準（ミリ秒） */
const T0 = 1_700_000_000_000;
const ms = (sec: number) => T0 + sec * 1000;

/** from 秒から 1 分ずつのまとまりにした、1 秒ごとの値 */
const pieces = (from: number, values: number[]): LiveScores[] => {
  const out: LiveScores[] = [];
  for (let i = 0; i < values.length; i += 60)
    out.push({ from: ms(from + i), scores: values.slice(i, i + 60) });
  return out;
};

/** [秒数, 値] の並び */
const valuesOf = (...parts: [number, number][]) =>
  parts.flatMap(([n, v]) => Array<number>(n).fill(v));

/** from 秒から to 秒まで、15 秒おきの 1 秒の無音 */
const cmSilences = (from: number, to: number): [number, number][] => {
  const out: [number, number][] = [];
  for (let t = from; t <= to; t += 15) out.push([ms(t - 0.5), ms(t + 0.5)]);
  return out;
};

describe('seriesFor', () => {
  it('まとまりの値を区間の秒に並べ、値のない秒は undefined', () => {
    const got = seriesFor([{ from: ms(2), scores: [0.5, 0.6] }], {
      from: T0 / 1000,
      to: T0 / 1000 + 5,
    });
    expect(got).toEqual([undefined, undefined, 0.5, 0.6, undefined]);
  });

  it('区間に値がなければ undefined', () => {
    expect(
      seriesFor([{ from: ms(100), scores: [1] }], { from: T0 / 1000, to: T0 / 1000 + 5 }),
    ).toBe(undefined);
  });
});

describe('detectLiveCm', () => {
  // 0〜1200 秒を見た。600〜690 秒が CM（ロゴが消え、15 秒おきの無音がある）
  const covered: [number, number][] = [[ms(0), ms(1200)]];
  const logo = pieces(0, valuesOf([600, 1], [90, 0], [510, 1]));
  const silences = cmSilences(600, 690);

  it('局ロゴを使う見分け方は、ロゴが消えて 15 秒おきの無音があるところを CM にする', () => {
    expect(detectLiveCm('combined', { covered, silences, logo })).toEqual([
      { from: ms(600), to: ms(690) },
    ]);
  });

  it('局ロゴの型ができていない区間は見分けない', () => {
    expect(detectLiveCm('combined', { covered, silences, logo: [] })).toEqual([]);
    expect(hasLiveLogo({ covered, silences, logo: [] })).toBe(false);
    expect(hasLiveLogo({ covered, silences, logo })).toBe(true);
  });

  it('型ができていない秒は、ロゴが出ているとみなす（CM にしない）', () => {
    // 600〜1200 秒の型がまだない。600〜690 秒の無音は CM の切れ目でも、ロゴが消えたとはみなさない
    const partial = pieces(0, valuesOf([600, 1]));
    expect(detectLiveCm('combined', { covered, silences, logo: partial })).toEqual([]);
  });

  it('見始めたところは前の枠の CM の残りにしない（E でも先頭を足さない）', () => {
    const head = pieces(0, valuesOf([5, 0], [1195, 1]));
    expect(
      detectLiveCm('combinedEdges', { covered, silences: [[ms(4.5), ms(5.5)]], logo: head }),
    ).toEqual([]);
  });

  it('解析した区間ごとに見分ける', () => {
    // 0〜1200 秒と 2000〜3200 秒を見た。2 つ目の区間の 2600〜2690 秒も CM
    const two: [number, number][] = [...covered, [ms(2000), ms(3200)]];
    const logo2 = [...logo, ...pieces(2000, valuesOf([600, 1], [90, 0], [510, 1]))];
    const silences2 = [...silences, ...cmSilences(2600, 2690)];
    expect(detectLiveCm('combined', { covered: two, silences: silences2, logo: logo2 })).toEqual([
      { from: ms(600), to: ms(690) },
      { from: ms(2600), to: ms(2690) },
    ]);
  });

  it('無音だけの見分け方は、ロゴがなくても見分ける', () => {
    expect(detectLiveCm('silence', { covered, silences })).toEqual([
      { from: ms(600), to: ms(690) },
    ]);
  });
});
