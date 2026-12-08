/**
 * CM の区間の見分け方（試験的な機能）。transcoder が取り出した手がかり（無音とシーンチェンジ）と、
 * 実況コメントから CM の区間を決める。見分け方をいくつも並べ、切り替えて見比べるためのもの。
 * 時刻はどれも秒（録画はファイルの先頭から、ライブは放送時刻の Unix 秒）。
 *
 * 実際の録画（地デジの TS）で確かめたこと:
 * - CM の切れ目には 0.6〜1.3 秒の無音があり、15 秒（ときどき 30 秒）おきに並ぶ
 * - 切れ目の無音から 0.5 秒以内に映像が切り替わる
 * - 「CM」と書くコメントはほとんどないが、CM の間はコメントの勢いが落ちる
 */

export type Span = { from: number; to: number };

export type CmSignals = {
  /** 無音の区間（[始まり, 終わり]） */
  silences: readonly (readonly [number, number])[];
  /** シーンチェンジの時刻 */
  cuts: readonly number[];
};

/** 見分け方。画面はこの順に A, B, C... と並べる */
export const CM_LOGICS = ['silence', 'silenceCut', 'comments', 'combined'] as const;
export type CmLogic = (typeof CM_LOGICS)[number];

/** 見分けられなかった理由。noComments: コメントがない・少ない */
export type CmResult = { ranges: Span[] } | { unavailable: 'noComments' };

/** CM の切れ目とみなす無音の長さ（秒） */
const BOUNDARY_MIN = 0.3;
const BOUNDARY_MAX = 3;
/** CM 1 本の長さ（秒）と、切れ目の間隔として許すずれ（秒）。間隔は 15 秒の 1〜4 倍 */
const CM_UNIT = 15;
const CM_TOLERANCE = 0.6;
const CM_MAX_MULTIPLE = 4;
/** 続けてこれだけの切れ目が並んだら CM とみなす（CM 2 本分） */
const MIN_BOUNDARIES = 3;
/** 切れ目の無音とシーンチェンジのずれの許し（キーフレームが 0.5 秒おきなので） */
const CUT_TOLERANCE = 1;
/** この範囲にシーンチェンジが 1 つもなければ、映像を読めなかったとみなし、シーンチェンジを問わない */
const CUT_COVERAGE = 30;

const isCmGap = (gap: number) => {
  const multiple = Math.round(gap / CM_UNIT);
  return (
    multiple >= 1 &&
    multiple <= CM_MAX_MULTIPLE &&
    Math.abs(gap - multiple * CM_UNIT) <= CM_TOLERANCE
  );
};

/** t の前後 tolerance 秒にシーンチェンジがあるか（cuts は時刻順） */
const cutNear = (cuts: readonly number[], t: number, tolerance: number) => {
  let lo = 0;
  let hi = cuts.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (cuts[mid] < t - tolerance) lo = mid + 1;
    else hi = mid;
  }
  return lo < cuts.length && cuts[lo] <= t + tolerance;
};

/** CM の切れ目の候補（無音の真ん中の時刻、時刻順）。requireCut なら映像も切り替わったものだけ */
export const cmBoundaries = (signals: CmSignals, requireCut: boolean): number[] => {
  const cuts = [...signals.cuts].sort((a, b) => a - b);
  return signals.silences
    .filter(([from, to]) => to - from >= BOUNDARY_MIN && to - from <= BOUNDARY_MAX)
    .map(([from, to]) => (from + to) / 2)
    .filter(
      (t) => !requireCut || cutNear(cuts, t, CUT_TOLERANCE) || !cutNear(cuts, t, CUT_COVERAGE),
    )
    .sort((a, b) => a - b);
};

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

// --- 実況コメントの勢い ---

/** 勢いを数える区切りと、なめらかにする幅（秒） */
const BIN = 5;
const SMOOTH = 30;
/** 勢いの基準（中央値）を取る幅（前後それぞれ、秒） */
const BASELINE = 300;
/** 基準のこの割合より勢いが落ちたら CM とみなす */
const DIP_RATIO = 0.4;
/** 基準がこれより少ない（SMOOTH 秒あたりのコメント数）ところは見分けない */
const MIN_BASELINE = 3;
/** コメントは場面より遅れるので、勢いの落ち込みをこれだけ前にずらす（秒） */
const COMMENT_LAG = 8;
/** これより短い落ち込みは CM とみなさない（秒） */
const MIN_DIP = 30;
/** これより少ないコメントでは勢いが当てにならない */
const MIN_COMMENTS = 100;
/** 「CM」と書くコメント（その前 COMMENT_KEYWORD_SPAN 秒を CM とみなす） */
// 大文字の CM だけを、英数字に挟まれていないときに数える（「170cm」「CMYK」は数えない）
const CM_KEYWORD =
  /(?<![A-Za-z0-9Ａ-Ｚａ-ｚ０-９])(?:CM|ＣＭ)(?![A-Za-zＡ-Ｚａ-ｚ])|シーエム|しーえむ/;
const COMMENT_KEYWORD_SPAN = 15;

export type CmComment = { at: number; text: string };

/** 区切りごとの、前後 SMOOTH/2 秒のコメント数 */
const commentRates = (times: readonly number[], span: Span) => {
  const n = Math.max(0, Math.ceil((span.to - span.from) / BIN));
  const counts = new Array<number>(n).fill(0);
  for (const at of times) {
    const i = Math.floor((at - span.from) / BIN);
    if (i >= 0 && i < n) counts[i]++;
  }
  const half = Math.round(SMOOTH / 2 / BIN);
  const prefix = [0];
  for (const c of counts) prefix.push(prefix[prefix.length - 1] + c);
  return counts.map((_, i) => prefix[Math.min(n, i + half + 1)] - prefix[Math.max(0, i - half)]);
};

const median = (values: number[]) => {
  if (values.length === 0) return 0;
  const sorted = [...values].sort((a, b) => a - b);
  return sorted[Math.floor(sorted.length / 2)];
};

/** コメントの勢いが周りより落ちた区間と「CM」と書くコメントの前を CM にする */
export const commentDips = (comments: readonly CmComment[], span: Span): CmResult => {
  const inSpan = comments.filter((c) => c.at >= span.from && c.at <= span.to);
  if (inSpan.length < MIN_COMMENTS) return { unavailable: 'noComments' };
  const rates = commentRates(
    inSpan.map((c) => c.at),
    span,
  );
  const window = Math.round(BASELINE / BIN);
  const dips: Span[] = [];
  let start: number | undefined;
  for (let i = 0; i <= rates.length; i++) {
    let dip = false;
    if (i < rates.length) {
      const base = median(rates.slice(Math.max(0, i - window), i + window + 1));
      dip = base >= MIN_BASELINE && rates[i] < base * DIP_RATIO;
    }
    if (dip && start === undefined) start = i;
    if (!dip && start !== undefined) {
      const from = span.from + start * BIN - COMMENT_LAG;
      const to = span.from + i * BIN - COMMENT_LAG;
      if (to - from >= MIN_DIP) dips.push({ from: Math.max(span.from, from), to });
      start = undefined;
    }
  }
  for (const c of inSpan) {
    if (CM_KEYWORD.test(c.text))
      dips.push({ from: Math.max(span.from, c.at - COMMENT_KEYWORD_SPAN), to: c.at });
  }
  return { ranges: mergeSpans(dips) };
};

/** 区間の中のコメント数を、長さあたりで */
const rateIn = (times: readonly number[], from: number, to: number) =>
  to > from ? times.filter((t) => t >= from && t < to).length / (to - from) : 0;

/** 周りと比べて、コメントの勢いがこの割合より少なければ CM とみなす（組み合わせ） */
const CONFIRM_RATIO = 0.7;
/** 周りとして見る幅（前後それぞれ、秒） */
const CONFIRM_AROUND = 180;

/**
 * 無音とシーンチェンジで見つけた CM のうち、コメントの勢いも落ちているものだけを残す。
 * コメントがコメントの遅れの分だけ後ろにずれることを見込んで比べる
 */
const confirmByComments = (
  ranges: Span[],
  comments: readonly CmComment[],
  span: Span,
): CmResult => {
  const times = comments.map((c) => c.at).filter((t) => t >= span.from && t <= span.to);
  if (times.length < MIN_COMMENTS) return { unavailable: 'noComments' };
  return {
    ranges: ranges.filter((r) => {
      const inside = rateIn(times, r.from + COMMENT_LAG, r.to + COMMENT_LAG);
      const before = rateIn(times, r.from - CONFIRM_AROUND, r.from);
      const after = rateIn(times, r.to + COMMENT_LAG, r.to + COMMENT_LAG + CONFIRM_AROUND);
      const around = (before + after) / 2;
      return around > 0 && inside < around * CONFIRM_RATIO;
    }),
  };
};

/**
 * 見分け方 logic で CM の区間を決める。span は対象の区間（録画はファイルの全体、ライブは巻き戻せる範囲）
 * - silence（A）: 15 秒の倍数の間隔で並ぶ無音
 * - silenceCut（B）: A のうち、映像も切り替わった無音だけを使う
 * - comments（C）: 実況コメントの勢いが落ちたところ
 * - combined（D）: B のうち、コメントの勢いも落ちているもの
 */
export const detectCm = (
  logic: CmLogic,
  input: { signals?: CmSignals; comments?: readonly CmComment[]; span: Span },
): CmResult => {
  const { signals, comments = [], span } = input;
  const empty = { silences: [], cuts: [] };
  switch (logic) {
    case 'silence':
      return { ranges: chainBoundaries(cmBoundaries(signals ?? empty, false)) };
    case 'silenceCut':
      return { ranges: chainBoundaries(cmBoundaries(signals ?? empty, true)) };
    case 'comments':
      return commentDips(comments, span);
    case 'combined':
      return confirmByComments(
        chainBoundaries(cmBoundaries(signals ?? empty, true)),
        comments,
        span,
      );
  }
};
