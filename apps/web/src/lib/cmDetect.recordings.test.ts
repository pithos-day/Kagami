import { writeFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import expected from './cmDetect.recordings.expected.json';
import recordings from './cmDetect.recordings.json';
import { type CmLogic, detectCm, type Span } from './cmDetect.ts';

/**
 * 実際の録画の手がかりで、人が確かめた CM の範囲と比べる。
 * 手がかりは解析で出した数字だけ（無音の区間と、1 秒ごとの番組ロゴ・局のウォーターマークの度合いを 100 倍した整数）。
 * 時刻は録画の先頭からの秒。cm は CM の区間、notCm は CM でないと確かめた区間（'all' なら cm の外はすべて）
 */
type Recording = {
  label: string;
  duration: number;
  lateStart: boolean;
  cm: number[][];
  notCm: number[][] | 'all';
  silences: number[][];
  logo: number[];
  watermark: number[];
};

/** 人が確かめた時刻の誤差として、区間の端からこれだけ（秒）は見ない */
const TOLERANCE = 1;

/** CM なのに取れなかった秒数（missed）と、CM でないのに CM にした秒数（extra） */
const grade = (r: Recording, detected: readonly Span[]) => {
  const covered = (s: number) => detected.some((d) => d.from <= s + 0.5 && s + 0.5 < d.to);
  const seconds = (spans: readonly number[][]) =>
    spans.flatMap(([from, to]) => {
      const out: number[] = [];
      for (let s = Math.ceil(from + TOLERANCE); s < to - TOLERANCE; s++) out.push(s);
      return out;
    });
  const notCm =
    r.notCm === 'all'
      ? Array.from({ length: Math.floor(r.duration) }, (_, s) => s).filter(
          (s) => !r.cm.some(([from, to]) => from - TOLERANCE <= s + 1 && s < to + TOLERANCE),
        )
      : seconds(r.notCm);
  return {
    missed: seconds(r.cm).filter((s) => !covered(s)).length,
    extra: notCm.filter(covered).length,
  };
};

const run = (logic: CmLogic, r: Recording) =>
  detectCm(
    logic,
    {
      silences: r.silences.map(([from, to]) => [from, to] as const),
      logo: r.logo.map((v) => v / 100),
      watermark: r.watermark.map((v) => v / 100),
    },
    { from: 0, to: r.duration },
    { lateStart: r.lateStart },
  );

/**
 * 録画ごとに許す、取りこぼしの秒数の上限（今の結果。悪くなったら落とす）。書いていない録画と誤検出は 0。
 * combined（D）は録画の先頭に残る前の枠の CM を足さないので、その分を取りこぼす
 */
const missedBudgets: Record<'combined' | 'combinedEdges', Record<string, number>> = {
  combined: {
    'TVh ドラマ（全体を確認）': 10,
    'TVh ドラマ・ウォーターマークなし（全体を確認）': 5,
    'UHB ニュース・短い CM あり': 3,
    'TVh 経済ニュース': 3,
    'UHB ニュース': 2,
  },
  combinedEdges: {},
};

describe.each(['combined', 'combinedEdges'] as const)('実際の録画（%s）', (logic) => {
  it.each((recordings as Recording[]).map((r) => [r.label, r] as const))('%s', (_, r) => {
    const { missed, extra } = grade(r, run(logic, r));
    expect(missed).toBeLessThanOrEqual(missedBudgets[logic][r.label] ?? 0);
    expect(extra).toBe(0);
  });
});

/**
 * transcoder も同じ見分け方（D・E）で CM を集める（apps/transcoder/internal/cmsignal/detect.go）。
 * 両方がこの結果と同じになることを確かめる。見分け方を変えたら UPDATE_CM_EXPECTED=1 で作り直し、Go も合わせる
 */
describe('transcoder と同じ結果', () => {
  const now = Object.fromEntries(
    (recordings as Recording[]).map((r) => [
      r.label,
      { combined: run('combined', r), combinedEdges: run('combinedEdges', r) },
    ]),
  );
  it('D・E の区間が記録した結果と同じ', () => {
    if (process.env.UPDATE_CM_EXPECTED)
      writeFileSync(
        new URL('./cmDetect.recordings.expected.json', import.meta.url),
        `${JSON.stringify(now, null, 2)}\n`,
      );
    else expect(now).toEqual(expected);
  });
});
