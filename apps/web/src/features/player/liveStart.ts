/**
 * ライブで最新（シークできるいちばん先）から何秒遅れて再生するか。
 * CM は変換から受け取ったコマと音で見つけるので、セグメントを待たずに見つかる。遅れはセグメントを読み込む余裕の分だけでよい。
 * 6 秒と比べて、遅れて見つかる CM が流れるのは 1 時間で数秒ほどしか増えない（TVh で計測）。
 * 見始め・切り替え・シークのどれでも、これより最新に近づけない
 */
export const LIVE_DELAY_SEC = 3;

/** ライブで動いてよいいちばん先（秒）。最新から LIVE_DELAY_SEC 手前で、シークできる範囲の先頭より前にはしない */
export const liveSeekLimit = (seekableStart: number, seekableEnd: number) =>
  Math.max(seekableStart, seekableEnd - LIVE_DELAY_SEC);

/** 再生の遅れがこれだけ足りなければ待つ（セグメントの長さの端数で待ち続けないよう、少しだけ甘くする） */
const LIVE_DELAY_TOLERANCE_SEC = 0.1;

/**
 * ライブの再生を始めてよいか。いまの位置のデータが読めていて、最新が LIVE_DELAY_SEC 以上先にあれば始める。
 * 見始めた直後や切り替えた直後は、変換し始めたばかりで最新が近いので、それだけたまるまで待つ
 */
export const liveDelayReached = ({
  currentTime,
  seekableEnd,
  hasData,
}: {
  currentTime: number;
  seekableEnd: number;
  hasData: boolean;
}) => hasData && seekableEnd - currentTime >= LIVE_DELAY_SEC - LIVE_DELAY_TOLERANCE_SEC;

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
 * hls.js は末尾から liveSyncDuration 秒手前から始めるが、いまの区間がそれより短いと
 * 開始位置が切れ目より前に入り、前に見た区間の最後を少し流してしまう。そのときはいまの区間の先頭から始める
 */
export const liveStartPosition = (
  fragments: readonly StartFragment[],
  liveSyncDuration: number,
): number => {
  const last = fragments.at(-1);
  if (!last) return -1;
  // いまの区間（最後のセグメントと切れ目でつながっていない範囲）の先頭
  const head = fragments.find((f) => f.cc === last.cc) ?? last;
  if (head === fragments[0]) return -1;
  const edge = last.start + last.duration;
  const liveSync = edge - liveSyncDuration;
  return liveSync < head.start ? head.start : -1;
};
