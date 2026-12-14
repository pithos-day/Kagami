/**
 * ライブをどの端末でも同じ場面で流すための計算。再生位置の放送時刻が「server の時計で、いまから LIVE_SYNC_DELAY_MS 前」に
 * なるように合わせる（ライブのセグメントの放送時刻は transcoder が画質によらずそろえて付ける）。
 * 少しのずれは再生速度を少しだけ変えて音を途切れさせずに詰め、大きくずれたら飛ぶ
 */

/**
 * ライブを、いまからこれだけ前の放送として流す。CM の区間が見つかるのに間に合い（流れ始めてから最大 5 秒ほど）、
 * 通信の遅い端末でもセグメントを先に読んでおける長さ
 */
export const LIVE_SYNC_DELAY_MS = 10_000;

/** ずれがこれ以内なら、そろっているとみなして普通の速さで流す */
const SYNCED_MS = 30;
/** ずれがこれより大きければ、速さを変えずに飛ぶ */
const SEEK_MS = 1000;
/** 見る人が動かした先がこれ以内なら、ライブ（合わせる位置）に戻ったとみなす。「ライブに戻る」は hls.js の位置へ飛ぶので少しずれる */
const REJOIN_MS = 4000;
/** 速さの変え方。ずれ 1 秒あたりの速さの変え幅と、変え幅の上限 */
const RATE_GAIN = 0.5;
const MAX_RATE_CHANGE = 0.05;

export type SyncAction =
  /** 再生位置を by 秒動かす */
  | { kind: 'seek'; by: number }
  /** 再生の速さを rate にする */
  | { kind: 'rate'; rate: number };

/**
 * 再生位置の放送時刻 wall（ミリ秒）を、server の時計でいま now のときにどう合わせるか。
 * wall が目標より先なら遅く、後ろなら速く流す
 */
export const liveSyncAction = (
  wall: number,
  now: number,
  delay = LIVE_SYNC_DELAY_MS,
): SyncAction => {
  const ahead = wall - (now - delay);
  if (Math.abs(ahead) > SEEK_MS) return { kind: 'seek', by: -ahead / 1000 };
  if (Math.abs(ahead) <= SYNCED_MS) return { kind: 'rate', rate: 1 };
  const change = Math.max(-MAX_RATE_CHANGE, Math.min(MAX_RATE_CHANGE, (ahead / 1000) * RATE_GAIN));
  return { kind: 'rate', rate: 1 - change };
};

/**
 * 見る人が再生位置を動かしたあと、合わせ続けるか。合わせる位置の近く（「ライブに戻る」など）なら合わせ、
 * 離れていれば巻き戻して見ているとみなして合わせない
 */
export const followsLive = (wall: number, now: number, delay = LIVE_SYNC_DELAY_MS): boolean =>
  Math.abs(wall - (now - delay)) <= REJOIN_MS;

/** server の時計を聞いた 1 回分。sent・received は端末の時計で聞いた・返ってきた時刻、server はそのときの server の時計 */
export type ClockSample = { sent: number; server: number; received: number };

/**
 * 端末の時計に足すと server の時計になる量（ミリ秒）。往復のいちばん短かった回を使い、
 * server が答えたのは往復の真ん中とみなす。聞けていなければ 0
 */
export const clockOffset = (samples: readonly ClockSample[]): number => {
  let best: ClockSample | undefined;
  for (const s of samples) {
    if (!best || s.received - s.sent < best.received - best.sent) best = s;
  }
  return best ? best.server - (best.sent + best.received) / 2 : 0;
};
