import { type CmLogic, detectCm, type Span, usesLogo } from './cmDetect.ts';

/** From（放送時刻のミリ秒）から 1 秒おきの値 */
export type LiveScores = { from: number; scores: number[] };

/** ライブの手がかり（放送時刻のミリ秒）。logo・watermark は前の transcoder は返さない */
export type LiveSignals = {
  silences: [number, number][];
  covered: [number, number][];
  logo?: LiveScores[];
  watermark?: LiveScores[];
};

/**
 * 区間（秒）の 1 秒ごとの値を、まとまりごとの値から並べる。値のない秒は undefined。
 * 値が 1 つもなければ undefined
 */
export const seriesFor = (
  pieces: readonly LiveScores[],
  span: Span,
): (number | undefined)[] | undefined => {
  const out: (number | undefined)[] = Array(Math.max(0, Math.ceil(span.to - span.from))).fill(
    undefined,
  );
  let found = false;
  for (const p of pieces) {
    p.scores.forEach((v, i) => {
      const k = Math.floor(p.from / 1000 + i - span.from);
      if (k >= 0 && k < out.length) {
        out[k] = v;
        found = true;
      }
    });
  }
  return found ? out : undefined;
};

/** 値のない秒を、ロゴが出ているとみなす値（値の上位 25%）で埋める（型がまだ作れていない区切りを CM にしない） */
const fillPresent = (series: readonly (number | undefined)[]): number[] => {
  const values = series.filter((v): v is number => v !== undefined).sort((a, b) => a - b);
  const high = values[Math.floor((values.length - 1) * 0.75)] ?? 0;
  return series.map((v) => v ?? high);
};

/**
 * ライブの CM の区間（放送時刻のミリ秒）。
 * 無音だけの見分け方は、解析した区間の全体をまとめて見分ける（見ていない間は無音もないので切れ目にならない）。
 * 局ロゴを使う見分け方は、つながった解析した区間ごとに見分ける（ロゴの度合いの大きさは区間ごとに合わせる）。
 * 局ロゴの型ができていない区間は見分けない。
 * ウォーターマークは、区間のすべての秒に値があるときだけ使う（値のない秒を消えているとみなさない）。
 * 見始めたところは前の枠の CM の残りではないので、先頭の CM（E）は足さない
 */
export const detectLiveCm = (logic: CmLogic, data: LiveSignals): Span[] => {
  if (data.covered.length === 0) return [];
  const silences = data.silences.map(([a, b]) => [a / 1000, b / 1000] as const);
  const toMs = (r: Span) => ({ from: r.from * 1000, to: r.to * 1000 });
  if (!usesLogo(logic)) {
    // 端まで広げるのは、解析した区間の端（見始めたときと、いま）
    const span = {
      from: Math.min(...data.covered.map(([from]) => from)) / 1000,
      to: Math.max(...data.covered.map(([, to]) => to)) / 1000,
    };
    return detectCm(logic, { silences }, span).map(toMs);
  }
  return data.covered.flatMap(([from, to]) => {
    const span = { from: from / 1000, to: to / 1000 };
    const logo = seriesFor(data.logo ?? [], span);
    if (!logo) return [];
    const watermark = seriesFor(data.watermark ?? [], span);
    const inside = silences.filter(([a, b]) => b >= span.from && a <= span.to);
    return detectCm(
      logic,
      {
        silences: inside,
        logo: fillPresent(logo),
        watermark: watermark?.every((v) => v !== undefined) ? (watermark as number[]) : [],
      },
      span,
      { lateStart: true },
    ).map(toMs);
  });
};

/** 局ロゴを使う見分け方で、局ロゴの型ができた区間があるか */
export const hasLiveLogo = (data: LiveSignals) =>
  data.covered.some(([from, to]) =>
    seriesFor(data.logo ?? [], { from: from / 1000, to: to / 1000 }),
  );
