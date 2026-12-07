/**
 * クリップのエディタで選ぶ範囲の計算。時間はどれもミリ秒で、ライブは放送時刻、録画はファイルの先頭からの時間。
 * ボタンを押した位置（anchor）から前 3 分（window）の中で、5〜60 秒を選ぶ。
 * 作れない範囲（短すぎる・長すぎる・見ていない区間を含む）やタイトルは、送る前にここで判定する（server でも断る）
 */

import { pad2 } from './format.ts';

/** クリップの長さの下限と上限。server と transcoder も同じ範囲に制限する */
const CLIP_MIN_MS = 5_000;
const CLIP_MAX_MS = 60_000;
/** 押した位置からさかのぼって選べる長さ */
const CLIP_WINDOW_MS = 3 * 60_000;
/** 開いたときに選んでおく長さ（押した位置の直前） */
const CLIP_DEFAULT_MS = 30_000;
/** タイトルの長さの上限（文字数）。server の store.MaxClipTitleLen と同じ */
export const CLIP_TITLE_MAX = 100;
/** 範囲の端を動かす細かさ */
const STEP_MS = 100;
/** 長さを比べるときの誤差（端を丸めたずれ） */
const LENGTH_SLACK_MS = 50;
/** 見た区間の端がずれていてよい長さ（セグメントの時刻の丸め。transcoder の edgeTolerance と同じ） */
const EDGE_SLACK_MS = 500;

export type Span = { from: number; to: number };

/** 押した位置 anchor から前 3 分。earliest より前（録画の先頭など）は含めない */
export const clipWindow = (anchor: number, earliest = Number.NEGATIVE_INFINITY): Span => ({
  from: Math.max(anchor - CLIP_WINDOW_MS, earliest),
  to: anchor,
});

/** 窓が最短の長さより短く、どこを選んでも作れない（録画の先頭のすぐ後で押したときなど） */
export const windowTooShort = (window: Span) => window.to - window.from < CLIP_MIN_MS;

const round = (ms: number) => Math.round(ms / STEP_MS) * STEP_MS;

/**
 * 開いたときに選んでおく範囲。押した位置の直前 30 秒にする。
 * 見た区間（available）が分かっていれば、押した位置にいちばん近い区間の中に収める
 */
export const initialSelection = (window: Span, available?: readonly Span[]): Span => {
  let room: Span = window;
  if (available) {
    const inside = available
      .map((r) => ({ from: Math.max(r.from, window.from), to: Math.min(r.to, window.to) }))
      .filter((r) => r.to - r.from > 0);
    const last = inside.at(-1);
    if (last) room = last;
  }
  const to = room.to;
  return { from: Math.max(room.from, to - CLIP_DEFAULT_MS), to };
};

/**
 * 範囲の片方の端を value へ動かす。窓の外には出さず、長さは 5〜60 秒に収める（もう片方の端は動かさない）。
 * 窓が 5 秒より短いときは、窓の中で動かせるところまでにする
 */
export const moveEdge = (
  selection: Span,
  edge: 'from' | 'to',
  value: number,
  window: Span,
): Span => {
  const v = round(value);
  if (edge === 'from') {
    const lo = Math.max(window.from, selection.to - CLIP_MAX_MS);
    const hi = Math.max(lo, selection.to - CLIP_MIN_MS);
    return { from: Math.min(Math.max(v, lo), hi), to: selection.to };
  }
  const hi = Math.min(window.to, selection.from + CLIP_MAX_MS);
  const lo = Math.min(hi, selection.from + CLIP_MIN_MS);
  return { from: selection.from, to: Math.max(Math.min(v, hi), lo) };
};

/** 長さを保ったまま範囲を delta だけ動かす。窓の端で止める */
export const moveSelection = (selection: Span, delta: number, window: Span): Span => {
  const length = selection.to - selection.from;
  const from = Math.min(Math.max(round(selection.from + delta), window.from), window.to - length);
  return { from, to: from + length };
};

/** span が見た区間のどれか 1 つに途切れずに収まっているか */
export const coveredBy = (available: readonly Span[], span: Span) =>
  available.some((r) => r.from <= span.from + EDGE_SLACK_MS && span.to - EDGE_SLACK_MS <= r.to);

/** ライブで見た区間のセグメント（transcoder の /api/play/window）。gap は前のセグメントとつながっていない */
export type WindowSegment = { at: number; duration: number; gap?: boolean };

/** セグメントを、途切れずに見た区間にまとめる */
export const segmentRanges = (segments: readonly WindowSegment[]): Span[] => {
  const ranges: Span[] = [];
  for (const s of segments) {
    const end = s.at + s.duration * 1000;
    const last = ranges.at(-1);
    if (last && !s.gap) last.to = Math.max(last.to, end);
    else ranges.push({ from: s.at, to: end });
  }
  return ranges;
};

/**
 * セグメントだけを並べたプレイリストを再生するときの、放送時刻 at の再生位置（秒）。
 * プレイリストの時間はセグメントの長さを足していったものになる（途切れた区間は詰まる）
 */
export const segmentMediaTime = (segments: readonly WindowSegment[], at: number) => {
  let elapsed = 0;
  for (const s of segments) {
    const end = s.at + s.duration * 1000;
    if (at < s.at) return elapsed;
    if (at < end) return elapsed + (at - s.at) / 1000;
    elapsed += s.duration;
  }
  return elapsed;
};

/** segmentMediaTime の逆。再生位置 time（秒）の放送時刻 */
export const segmentWallTime = (segments: readonly WindowSegment[], time: number) => {
  let elapsed = 0;
  for (const s of segments) {
    if (time < elapsed + s.duration) return s.at + (time - elapsed) * 1000;
    elapsed += s.duration;
  }
  const last = segments.at(-1);
  return last ? last.at + last.duration * 1000 : undefined;
};

/** クリップを作れない理由 */
export type ClipProblem = 'unavailable' | 'short' | 'long' | 'outside' | 'title';

/** クリップを作れるか。作れなければ理由を返す（範囲の理由を先に見る） */
export const clipProblem = ({
  selection,
  window,
  title,
  available,
}: {
  selection: Span;
  window: Span;
  title: string;
  /** 見た区間。分からなければ（まだ読み込んでいない）判定しない */
  available?: readonly Span[];
}): ClipProblem | undefined => {
  const length = selection.to - selection.from;
  if (length < CLIP_MIN_MS - LENGTH_SLACK_MS) return 'short';
  if (length > CLIP_MAX_MS + LENGTH_SLACK_MS) return 'long';
  if (selection.from < window.from - LENGTH_SLACK_MS || selection.to > window.to + LENGTH_SLACK_MS)
    return 'outside';
  if (available && !coveredBy(available, selection)) return 'unavailable';
  if (!validClipTitle(title)) return 'title';
  return undefined;
};

/** タイトルが使えるか（前後の空白を除いて 1〜100 文字、改行なし） */
export const validClipTitle = (title: string) => {
  const trimmed = title.trim();
  const length = [...trimmed].length;
  return length > 0 && length <= CLIP_TITLE_MAX && !/[\r\n]/.test(trimmed);
};

/** 長さ（ミリ秒）を「12.3 秒」のように出すための数（小数 1 桁） */
export const clipSeconds = (ms: number) => (Math.round(ms / 100) / 10).toFixed(1);

/** 押した位置からどれだけ前か（「-1:23.4」） */
export const beforeAnchor = (ms: number, anchor: number) => {
  const d = Math.max(0, Math.round((anchor - ms) / 100));
  const tenths = d % 10;
  const s = Math.floor(d / 10);
  return `-${Math.floor(s / 60)}:${pad2(s % 60)}.${tenths}`;
};
