/**
 * ライブのタイムシフトの時刻計算。hls.js のフラグメントは再生位置（秒）と放送時刻（PROGRAM-DATE-TIME）を持つ。
 * transcoder は切れ目と先頭にだけ時刻を付けるので、ほかは前のフラグメントの続きとして求める
 */

export type Fragment = { start: number; duration: number; programDateTime: number | null };

type Timed = { start: number; duration: number; at: number };

/** 放送時刻が隣とこれ以上離れていたら、見ていない区間とみなす */
const GAP_MS = 1500;

export type Range = { from: number; to: number };

export const timedFragments = (fragments: readonly Fragment[]): Timed[] => {
  const timed: Timed[] = [];
  for (const f of fragments) {
    const prev = timed.at(-1);
    const at = f.programDateTime ?? (prev ? prev.at + prev.duration * 1000 : undefined);
    if (at === undefined) continue;
    timed.push({ start: f.start, duration: f.duration, at });
  }
  return timed;
};

/** 巻き戻せる区間（放送時刻）。つながっているフラグメントをまとめる */
export const availableRanges = (fragments: readonly Timed[]): Range[] => {
  const ranges: Range[] = [];
  for (const f of fragments) {
    const end = f.at + f.duration * 1000;
    const last = ranges.at(-1);
    if (last && Math.abs(f.at - last.to) <= GAP_MS) last.to = end;
    else ranges.push({ from: f.at, to: end });
  }
  return ranges;
};

/** 放送時刻 wall の再生位置。見ていない区間なら、その次に見た区間の先頭にする */
export const mediaTimeAt = (fragments: readonly Timed[], wall: number): number | undefined => {
  for (const f of fragments) {
    const end = f.at + f.duration * 1000;
    if (wall < f.at) return f.start;
    if (wall < end) return f.start + (wall - f.at) / 1000;
  }
  const last = fragments.at(-1);
  return last ? last.start + last.duration : undefined;
};

/** 再生位置 time の放送時刻 */
export const wallTimeAt = (fragments: readonly Timed[], time: number): number | undefined => {
  let found: Timed | undefined;
  for (const f of fragments) {
    if (f.start > time) break;
    found = f;
  }
  if (!found) return fragments[0]?.at;
  return found.at + Math.min(time - found.start, found.duration) * 1000;
};
