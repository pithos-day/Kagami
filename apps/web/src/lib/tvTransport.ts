import type { Tv, TvCommand, TvTransport } from '../api/kagami/tvs.ts';
import { formatClock, formatProgramTime, liveTimeLabel } from '../features/player/timeline.ts';
import type { Span } from './cmDetect.ts';
import { cmSkipTarget } from './cmEffect.ts';

/**
 * リモコンの再生バー。TV が報告した再生位置（放送時刻）から、いまの位置を見積もり、動かす先を決める。
 * ライブのタイムシフトも録画も、PlaybackHandle と同じく放送時刻で扱う
 */

/**
 * いま流しているものの再生位置。チャンネルや録画を変えた直後に残っている、前のものの報告は使わない
 */
export const currentTransport = (
  tv: Pick<Tv, 'power' | 'channelId' | 'recorded' | 'playback'>,
): TvTransport | undefined => {
  const p = tv.playback;
  if (!tv.power || !p?.transport) return undefined;
  const same = tv.recorded
    ? p.recordedId === tv.recorded.id
    : !p.recordedId && p.channelId === tv.channelId;
  return same ? p.transport : undefined;
};

/**
 * いまの再生位置の見積もり。receivedAt はリモコンが報告を受け取った時刻（リモコンの時計）。
 * TV と時計を合わせなくて済むよう、位置を読んでからの時間（age）と受け取ってからの時間を足す。
 * 進めるのは再生中（playing）だけ。開き始め・止まっている・失敗・終わりまで流したときは報告の位置のまま
 */
export const estimateWall = (t: TvTransport, receivedAt: number, now: number, playing: boolean) =>
  t.paused || !playing
    ? t.wall
    : Math.min(t.to, t.wall + (t.age ?? 0) + Math.max(0, now - receivedAt));

/** TV が位置を読んだ時刻（リモコンの時計） */
export const snapshotAt = (t: TvTransport, receivedAt: number) => receivedAt - (t.age ?? 0);

/**
 * 再生バーで選んだ放送時刻を、動ける位置にする。バーの外はバーの端に、再生できる区間の外は一番近い区間の端にする
 * （ライブで未来を選んだら最新へ、見ていない区間を選んだら前後の見た区間へ）
 */
export const clampSeek = (wall: number, t: Pick<TvTransport, 'from' | 'to' | 'ranges'>) => {
  const w = Math.min(Math.max(wall, t.from), t.to);
  const ranges = t.ranges;
  if (!ranges || ranges.length === 0) return w;
  if (ranges.some(([from, to]) => from <= w && w <= to)) return w;
  let best = w;
  let distance = Number.POSITIVE_INFINITY;
  for (const edge of ranges.flat()) {
    const d = Math.abs(edge - w);
    if (d < distance) {
      distance = d;
      best = edge;
    }
  }
  return best;
};

/**
 * TV に送るシークの行き先。動ける位置にして（clampSeek）、ミリ秒の整数にする
 * （再生バーの押した位置から求めた時刻は小数になり、server は整数でないと受け付けない）
 */
export const seekTarget = (wall: number, t: Pick<TvTransport, 'from' | 'to' | 'ranges'>) =>
  Math.round(clampSeek(wall, t));

/** バーの中の位置（0〜1） */
export const transportRatio = (t: Pick<TvTransport, 'from' | 'to'>, wall: number) =>
  t.to > t.from ? Math.min(1, Math.max(0, (wall - t.from) / (t.to - t.from))) : 0;

/**
 * 再生位置の表示。ライブは放送中の番組の開始からの時間（分からなければ放送時刻）、録画は録画の先頭からの時間と長さ
 */
export const transportLabel = (
  t: Pick<TvTransport, 'from' | 'to'>,
  wall: number,
  live: boolean,
  programStart?: number,
) =>
  live
    ? (liveTimeLabel({ wall, programStart, withName: false }) ?? formatClock(wall))
    : `${formatProgramTime((wall - t.from) / 1000)} / ${formatProgramTime((t.to - t.from) / 1000)}`;

/** 再生バーで、選んだ位置に出す時刻（ライブは番組の開始からの時間、録画は先頭からの時間） */
export const transportPointLabel = (
  t: Pick<TvTransport, 'from'>,
  wall: number,
  live: boolean,
  programStart?: number,
) =>
  live
    ? (liveTimeLabel({ wall, programStart, withName: false }) ?? formatClock(wall))
    : formatProgramTime((wall - t.from) / 1000);

/**
 * リモコンの再生バー（プレイヤーと同じ SeekBarView）に出す位置。どれもバーの中の 0〜1。
 * ライブはいま（now）より右は未来なので動かせない。再生できる区間が報告になければ全体を再生できるとする
 */
export const transportBar = (
  t: Pick<TvTransport, 'from' | 'to' | 'ranges'>,
  wall: number,
  live: boolean,
  now: number,
) => ({
  position: transportRatio(t, wall),
  ranges: (t.ranges && t.ranges.length > 0 ? t.ranges : [[t.from, t.to] as [number, number]]).map(
    ([from, to]) => ({ from: transportRatio(t, from), to: transportRatio(t, to) }),
  ),
  maxSeekable: live ? transportRatio(t, now) : 1,
  /** バーの中の位置の放送時刻 */
  wallAt: (ratio: number) => t.from + ratio * (t.to - t.from),
});

/**
 * 視聴用ページで動かす再生の操作。seen は最後に動かした（開いたときにあった）操作の番号で、
 * それより新しい操作だけを返す（チャンネルを変える前の操作はしない）
 */
export const nextCommand = (seen: number, command: TvCommand | undefined) =>
  command && command.seq > seen ? command : undefined;

/** シークを送ってから、TV の報告がこれ以内の位置になったら動いたとみなす */
const SEEK_SETTLED_MS = 5000;
/** シークを送ってから、これだけたっても動かなければ TV の報告に戻す */
const SEEK_TIMEOUT_MS = 8000;

/**
 * 送ったシークの行き先をバーに出すのをやめてよいか。送ったあとに読んだ位置が行き先の近くか、待ちすぎたら true。
 * 送った直後に届く報告（動く前に読んだ位置）でバーが戻らないようにする
 */
export const seekSettled = (
  pending: { wall: number; at: number },
  t: TvTransport | undefined,
  receivedAt: number,
  now: number,
) =>
  now - pending.at > SEEK_TIMEOUT_MS ||
  (t !== undefined &&
    snapshotAt(t, receivedAt) > pending.at &&
    Math.abs(t.wall - pending.wall) < SEEK_SETTLED_MS);

/** CM の終わりまでこれより短ければ、リモコンに「CM をスキップ」を出さない（プレイヤーと同じ 2 秒） */
const CM_SKIP_MIN_REMAINING_MS = 2000;

/**
 * 再生バーに出す CM の区間（0〜1）。ライブはまだ来ていない先（now より後）を切り詰め、バーの外に出たものは捨てる
 */
export const transportCm = (
  t: Pick<TvTransport, 'from' | 'to'>,
  cm: readonly Span[] | undefined,
  live: boolean,
  now: number,
) =>
  cm
    ?.map((r) => ({
      from: transportRatio(t, r.from),
      to: transportRatio(t, live ? Math.min(r.to, now) : r.to),
    }))
    .filter((r) => r.to > r.from);

/**
 * TV が CM の中にいるとき、リモコンの「CM をスキップ」で飛ぶ先（CM の終わり）。飛べなければ undefined。
 * ライブは最新（atLive）なら先がなく、そうでなければ受けた区間の終わり（なければ now）まで。録画は録画の終わりまで
 */
export const transportCmSkip = (
  t: Pick<TvTransport, 'to' | 'ranges'>,
  cm: readonly Span[] | undefined,
  wall: number,
  { live, atLive, now }: { live: boolean; atLive: boolean; now: number },
) => {
  if (live && atLive) return undefined;
  const reachableEnd = live ? Math.min(now, t.ranges?.at(-1)?.[1] ?? now) : t.to;
  return cmSkipTarget(cm, wall, { minRemaining: CM_SKIP_MIN_REMAINING_MS, reachableEnd });
};
