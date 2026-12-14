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
 * hls.js は末尾から liveSyncDurationCount × TARGETDURATION 手前から始めるが、いまの区間がそれより短いと
 * 開始位置が切れ目より前に入り、前に見た区間の最後を少し流してしまう。そのときはいまの区間の先頭から始める
 */
export const liveStartPosition = (
  fragments: readonly StartFragment[],
  targetDuration: number,
  liveSyncDurationCount: number,
): number => {
  const last = fragments.at(-1);
  if (!last) return -1;
  // いまの区間（最後のセグメントと切れ目でつながっていない範囲）の先頭
  const head = fragments.find((f) => f.cc === last.cc) ?? last;
  if (head === fragments[0]) return -1;
  const edge = last.start + last.duration;
  const liveSync = edge - liveSyncDurationCount * targetDuration;
  return liveSync < head.start ? head.start : -1;
};

/**
 * ライブを読み込み始める前に待つ秒数。いまの区間の先頭から始める（liveStartPosition）ときは、プレイリストの末尾との差が
 * liveSyncDurationCount × TARGETDURATION に届かず、そのままライブの末尾に近いところを再生し続ける（hls.js は後から
 * 遅らせない）。ライブを遅らせて見たいときは、差が届くまで待ってから読み込み始める。待たなくてよければ 0
 */
export const liveStartWait = (
  fragments: readonly StartFragment[],
  targetDuration: number,
  liveSyncDurationCount: number,
): number => {
  const start = liveStartPosition(fragments, targetDuration, liveSyncDurationCount);
  const last = fragments.at(-1);
  if (start < 0 || !last) return 0;
  const behind = last.start + last.duration - start;
  return Math.max(0, liveSyncDurationCount * targetDuration - behind);
};
