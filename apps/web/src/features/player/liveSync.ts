import type Hls from 'hls.js';
import { serverClockOffset } from '../../api/kagami/clock.ts';
import { followsLive, liveSyncAction } from '../../lib/liveSync.ts';
import { timedFragments, wallTimeAt } from './timeline.ts';

/** 合わせ方を見直す間隔（ミリ秒） */
const TICK_MS = 500;

/**
 * ライブの再生位置を、どの端末でも同じ放送時刻（server の時計でいまから LIVE_SYNC_DELAY_MS 前）に合わせ続ける。
 * 見る人が一時停止したり、ライブから離れた位置へ動かしたりしたら（巻き戻して見ている）合わせるのをやめ、
 * 「ライブに戻る」などで合わせる位置の近くへ戻ったらまた合わせる。
 * 見る人が再生の速さを変えているあいだは合わせない。止めるときに呼ぶ関数を返す
 */
export const attachLiveSync = (video: HTMLVideoElement, hls: Hls): (() => void) => {
  let offset = 0;
  void serverClockOffset().then((value) => {
    offset = value;
  });
  let following = true;
  // 合わせるために変えた速さ（見る人が変えた速さと見分ける）と、自分で動かした再生位置
  let ownRate: number | undefined;
  let ownSeek = false;
  let movedByViewer = false;

  const wall = () => {
    const details = hls.levels[Math.max(hls.currentLevel, 0)]?.details;
    if (!details?.live) return undefined;
    return wallTimeAt(timedFragments(details.fragments), video.currentTime);
  };
  const resetRate = () => {
    if (ownRate !== undefined && video.playbackRate === ownRate) video.playbackRate = 1;
    ownRate = undefined;
  };
  const onSeeking = () => {
    if (ownSeek) ownSeek = false;
    else movedByViewer = true;
  };
  const onPause = () => {
    // 一時停止したら、そこから巻き戻して見ているのと同じにする
    following = false;
    resetRate();
  };
  video.addEventListener('seeking', onSeeking);
  video.addEventListener('pause', onPause);

  const tick = () => {
    if (video.paused || video.seeking || video.readyState < HTMLMediaElement.HAVE_FUTURE_DATA)
      return;
    const at = wall();
    if (at === undefined) return;
    const now = Date.now() + offset;
    if (movedByViewer) {
      movedByViewer = false;
      following = followsLive(at, now);
      if (!following) resetRate();
    }
    if (!following) return;
    // 見る人が速さを変えていれば任せる
    if (video.playbackRate !== 1 && video.playbackRate !== ownRate) return;
    const action = liveSyncAction(at, now);
    if (action.kind === 'seek') {
      resetRate();
      ownSeek = true;
      video.currentTime += action.by;
    } else if (video.playbackRate !== action.rate) {
      video.playbackRate = action.rate;
      ownRate = action.rate;
    }
  };
  const id = setInterval(tick, TICK_MS);
  return () => {
    clearInterval(id);
    video.removeEventListener('seeking', onSeeking);
    video.removeEventListener('pause', onPause);
    resetRate();
  };
};
