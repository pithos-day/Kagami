/** 再生の始め方。ライブは最新から遅れるまで待ち、音ありの自動再生を止められたら音を消して始める */

import { liveDelayReached } from './liveStart.ts';
import { seekableEnd } from './seek.ts';

/** 遅れがたまったかを見る間隔（ミリ秒） */
const LIVE_WAIT_POLL_MS = 200;

/**
 * 遅れがたまるのを待つ上限（ミリ秒）。ふつうは数秒でたまる。
 * 一時停止のあいだ hls.js はバッファの穴を飛ばさないので、開始位置が穴に入ると待ち続ける。そのときは再生して hls.js に任せる
 */
export const LIVE_WAIT_MAX_MS = 15_000;

/**
 * 再生を始める。音ありの自動再生をブラウザに止められたとき（NotAllowedError）は、
 * onBlocked があれば音を消して再生し、知らせる（なければ止まったままにして、操作部で再生してもらう）
 */
export const startPlayback = (video: HTMLVideoElement, onBlocked?: () => void) =>
  video.play().catch((e: unknown) => {
    if (!onBlocked || !(e instanceof DOMException) || e.name !== 'NotAllowedError') return;
    video.muted = true;
    void video.play().catch(() => {});
    onBlocked();
  });

type DelayedOptions = {
  /** ライブか。録画などは待たずに再生する */
  live: boolean;
  /** 待ち始めたとき（true）と、再生を始めたとき（false） */
  onWaiting: (waiting: boolean) => void;
  /** startPlayback の onBlocked */
  onBlocked?: () => void;
  now?: () => number;
};

/**
 * ライブなら、最新から LIVE_DELAY_SEC 遅れるまで待ってから再生する。止めるときに呼ぶ関数を返す。
 *
 * 待っているあいだは、ほかの所（リモコンの「再生」、操作部、メディアキーなど）が再生させても止め直す。
 * 先に再生が始まると、再生位置が最新のすぐ手前を進み続けて遅れがたまらず、待っている表示が消えなくなる
 */
export const playWhenDelayed = (
  video: HTMLVideoElement,
  { live, onWaiting, onBlocked, now = () => performance.now() }: DelayedOptions,
): (() => void) => {
  let timer: ReturnType<typeof setInterval> | undefined;
  const hold = () => video.pause();
  const stop = () => {
    clearInterval(timer);
    video.removeEventListener('play', hold);
  };
  const startedAt = now();
  const tryPlay = () => {
    const reached =
      !live ||
      now() - startedAt >= LIVE_WAIT_MAX_MS ||
      liveDelayReached({
        currentTime: video.currentTime,
        seekableEnd: seekableEnd(video),
        hasData: video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA,
      });
    if (!reached) return false;
    stop();
    onWaiting(false);
    void startPlayback(video, onBlocked);
    return true;
  };
  if (!tryPlay()) {
    onWaiting(true);
    // 待ち始める前に、もう再生させられていることがある（video を受け取った所が、プレイリストを読み終える前に呼ぶ）
    if (!video.paused) video.pause();
    video.addEventListener('play', hold);
    timer = setInterval(tryPlay, LIVE_WAIT_POLL_MS);
  }
  return stop;
};
