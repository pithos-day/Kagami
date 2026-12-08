/**
 * CM の区間の見分け方（試験的な機能）。transcoder が取り出した手がかり（無音）から CM の区間を決める。
 * 見分け方をいくつも並べ、切り替えて見比べるためのもの。
 * 時刻はどれも秒（録画はファイルの先頭から、ライブは放送時刻の Unix 秒）。
 *
 * 実際の録画（地デジの TS）で確かめたこと:
 * - CM の切れ目には 0.6〜1.4 秒の無音（-50dB 以下）があり、15 秒（ときどき 30 秒）おきに並ぶ
 * - CM の入りには 5 秒おきの長い無音があり、そのあとに 15 秒の倍数に並ばない番宣が 2 分ほど続くことがある
 * - 0.8 秒以上の無音は番組の本編にはほぼなく、CM の前後にだけある
 * - 録画は CM の途中から始まることがある
 * - 実況コメントの勢いでは見分けられない（勢いが落ちる理由が CM に限らない）
 * - シーンチェンジも条件にしても、TS では無音だけと同じになり、キーフレームの少ない mp4 では
 *   切れ目を取りこぼす（transcoder は手がかりとして取り出しているが、ここでは使わない）
 */

export type Span = { from: number; to: number };

export type CmSignals = {
  /** 無音の区間（[始まり, 終わり]） */
  silences: readonly (readonly [number, number])[];
};

/** 見分け方。画面はこの順に A, B, C... と並べる */
export const CM_LOGICS = ['silence', 'extended'] as const;
export type CmLogic = (typeof CM_LOGICS)[number];

/** CM の切れ目とみなす無音の長さ（秒） */
const BOUNDARY_MIN = 0.3;
const BOUNDARY_MAX = 3;
/** CM 1 本の長さ（秒）と、切れ目の間隔として許すずれ（秒）。間隔は 15 秒の 1〜4 倍 */
const CM_UNIT = 15;
const CM_TOLERANCE = 0.6;
const CM_MAX_MULTIPLE = 4;
/** 続けてこれだけの切れ目が並んだら CM とみなす（CM 2 本分） */
const MIN_BOUNDARIES = 3;
/** CM を広げる先にする長い無音（秒）。本編にはほぼない長さ */
const ANCHOR_MIN = 0.8;
/** CM の前後のこれ以内に長い無音があれば、そこまで CM を広げる（秒。番宣の 2 分ほどを越えられる長さ） */
const EXTEND_GAP = 130;
/** CM が対象の区間の端からこれ以内で始まる・終わるなら、端まで広げる（秒） */
const EDGE = 30;

const isCmGap = (gap: number) => {
  const multiple = Math.round(gap / CM_UNIT);
  return (
    multiple >= 1 &&
    multiple <= CM_MAX_MULTIPLE &&
    Math.abs(gap - multiple * CM_UNIT) <= CM_TOLERANCE
  );
};

/** CM の切れ目の候補（無音の真ん中の時刻、時刻順）。minDuration 秒以上の無音を使う */
export const cmBoundaries = (signals: CmSignals, minDuration = BOUNDARY_MIN): number[] =>
  signals.silences
    .filter(([from, to]) => to - from >= minDuration && to - from <= BOUNDARY_MAX)
    .map(([from, to]) => (from + to) / 2)
    .sort((a, b) => a - b);

/**
 * 切れ目が 15 秒の倍数の間隔で MIN_BOUNDARIES 個以上続くところを CM にする。
 * 間隔が合わない切れ目（CM の中の無音など）は飛ばして、次に合うものへつなぐ
 */
export const chainBoundaries = (boundaries: readonly number[]): Span[] => {
  const ranges: Span[] = [];
  const used = new Set<number>();
  for (let i = 0; i < boundaries.length; i++) {
    if (used.has(i)) continue;
    const chain = [i];
    for (let last = i; ; ) {
      let next = -1;
      for (let j = last + 1; j < boundaries.length; j++) {
        const gap = boundaries[j] - boundaries[last];
        if (gap > CM_UNIT * CM_MAX_MULTIPLE + CM_TOLERANCE) break;
        if (isCmGap(gap)) {
          next = j;
          break;
        }
      }
      if (next < 0) break;
      chain.push(next);
      last = next;
    }
    if (chain.length < MIN_BOUNDARIES) continue;
    for (const k of chain) used.add(k);
    ranges.push({ from: boundaries[chain[0]], to: boundaries[chain[chain.length - 1]] });
  }
  return mergeSpans(ranges);
};

/**
 * CM を、前後 EXTEND_GAP 秒以内にある長い無音（anchors）まで広げる。広げた先からさらに広げる。
 * 対象の区間（span）の端から EDGE 秒以内なら端まで広げる
 */
export const extendSpans = (
  ranges: readonly Span[],
  anchors: readonly number[],
  span: Span,
): Span[] =>
  mergeSpans(
    ranges.map((r) => {
      let { from, to } = r;
      for (;;) {
        const earlier = anchors.filter((a) => a < from && from - a <= EXTEND_GAP);
        if (earlier.length === 0) break;
        from = Math.min(...earlier);
      }
      for (;;) {
        const later = anchors.filter((a) => a > to && a - to <= EXTEND_GAP);
        if (later.length === 0) break;
        to = Math.max(...later);
      }
      if (from - span.from <= EDGE) from = span.from;
      if (span.to - to <= EDGE) to = span.to;
      return { from, to };
    }),
  );

/** 重なる・1 秒以内で接する区間をつなげる */
export const mergeSpans = (spans: readonly Span[]): Span[] => {
  const sorted = [...spans].sort((a, b) => a.from - b.from);
  const out: Span[] = [];
  for (const s of sorted) {
    const last = out[out.length - 1];
    if (last && s.from <= last.to + 1) last.to = Math.max(last.to, s.to);
    else out.push({ ...s });
  }
  return out;
};

/**
 * 見分け方 logic で CM の区間を決める。span は対象の区間（録画はファイルの全体、ライブは解析した区間）
 * - silence（A）: 15 秒の倍数の間隔で並ぶ無音
 * - extended（B）: A を、前後の長い無音（番宣の入り）と対象の区間の端まで広げる
 */
export const detectCm = (logic: CmLogic, signals: CmSignals, span: Span): Span[] => {
  const ranges = chainBoundaries(cmBoundaries(signals));
  if (logic === 'silence') return ranges;
  return extendSpans(ranges, cmBoundaries(signals, ANCHOR_MIN), span);
};
