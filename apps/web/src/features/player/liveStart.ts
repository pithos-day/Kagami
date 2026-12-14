/** プレイリストのセグメント（hls.js の Fragment のうち、開始位置を決めるのに使うところ） */
export type StartFragment = {
  start: number;
  duration: number;
  /** 切れ目（EXT-X-DISCONTINUITY）ごとに増える番号 */
  cc: number;
};

/**
 * ライブを開き始める位置（秒）。hls.js に任せてよければ -1。
 *
 * ライブのプレイリストは前に見た区間も残すので、見始めた直後は「前に見た区間・切れ目・いま変換し始めた数秒」になる。
 * hls.js は末尾から behind 秒（liveSyncDuration、なければ liveSyncDurationCount × TARGETDURATION）手前から始めるが、
 * いまの区間がそれより短いと開始位置が切れ目より前に入り、前に見た区間の最後を少し流してしまう。
 * そのときはいまの区間の先頭から始める
 */
export const liveStartPosition = (fragments: readonly StartFragment[], behind: number): number => {
  const last = fragments.at(-1);
  if (!last) return -1;
  // いまの区間（最後のセグメントと切れ目でつながっていない範囲）の先頭
  const head = fragments.find((f) => f.cc === last.cc) ?? last;
  if (head === fragments[0]) return -1;
  const edge = last.start + last.duration;
  const liveSync = edge - behind;
  return liveSync < head.start ? head.start : -1;
};

/**
 * ライブを読み込み始める前に待つ秒数。いまの区間の先頭から始める（liveStartPosition）ときは、プレイリストの末尾との差が
 * behind 秒に届かず、そのままライブの末尾に近いところを再生し続ける。どの端末でも同じ放送時刻を流すときは、
 * 差が届くまで待ってから読み込み始める。待たなくてよければ 0
 */
export const liveStartWait = (fragments: readonly StartFragment[], behind: number): number => {
  const start = liveStartPosition(fragments, behind);
  const last = fragments.at(-1);
  if (start < 0 || !last) return 0;
  return Math.max(0, behind - (last.start + last.duration - start));
};
