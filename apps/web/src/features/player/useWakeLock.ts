import { useEffect } from 'react';

/**
 * 再生している間は画面を消さない（Screen Wake Lock API）。
 * ブラウザはタブを隠すとロックを外すので、表示に戻ったら取り直す。HTTPS で開いたときだけ使える
 */
export const useWakeLock = (video: HTMLVideoElement) => {
  useEffect(() => {
    if (!('wakeLock' in navigator)) return;
    let sentinel: WakeLockSentinel | undefined;
    let requesting = false;
    let wanted = false;

    const release = () => {
      const current = sentinel;
      sentinel = undefined;
      void current?.release().catch(() => {});
    };
    const acquire = async () => {
      if (requesting || (sentinel && !sentinel.released)) return;
      if (document.visibilityState !== 'visible') return;
      requesting = true;
      try {
        sentinel = await navigator.wakeLock.request('screen');
      } catch {
        // 電池が少ないときなどは取れない。再生には関係ないので何もしない
      } finally {
        requesting = false;
      }
      // 取っている間に止めたら、すぐ外す
      if (!wanted) release();
    };
    const update = () => {
      wanted = !video.paused && !video.ended;
      if (wanted) void acquire();
      else release();
    };

    const events = ['play', 'playing', 'pause', 'ended'];
    for (const name of events) video.addEventListener(name, update);
    document.addEventListener('visibilitychange', update);
    update();
    return () => {
      wanted = false;
      for (const name of events) video.removeEventListener(name, update);
      document.removeEventListener('visibilitychange', update);
      release();
    };
  }, [video]);
};
