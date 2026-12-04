/** 勢いのグラフの区切りの数 */
const HEATMAP_BINS = 100;

/**
 * 録画の中のコメントの勢い。録画を HEATMAP_BINS 個に区切って数え、なめらかにしてから一番多いところを 1 にする。
 * startMs は録画ファイルの先頭の放送時刻、durationSec は長さ。コメントがなければ undefined
 */
export const commentHeatmap = (
  comments: readonly { at: number }[],
  startMs: number,
  durationSec: number,
  bins = HEATMAP_BINS,
): number[] | undefined => {
  if (!(durationSec > 0) || comments.length === 0) return undefined;
  const counts = new Array<number>(bins).fill(0);
  const span = durationSec * 1000;
  for (const c of comments) {
    const r = (c.at - startMs) / span;
    if (r < 0 || r >= 1) continue;
    counts[Math.floor(r * bins)]++;
  }
  // 隣と平均して山をなめらかにする（1 区切りだけ飛び出すとグラフが読みにくい）
  const smooth = counts.map((_, i) => {
    let sum = 0;
    let n = 0;
    for (let j = i - 2; j <= i + 2; j++) {
      if (j < 0 || j >= bins) continue;
      const w = 3 - Math.abs(i - j);
      sum += counts[j] * w;
      n += w;
    }
    return sum / n;
  });
  const max = Math.max(...smooth);
  if (max === 0) return undefined;
  return smooth.map((v) => v / max);
};
