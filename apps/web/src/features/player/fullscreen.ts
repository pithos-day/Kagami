import { useEffect, useState } from 'react';

type WebkitElement = HTMLElement & { webkitRequestFullscreen?: () => void };
type WebkitDocument = Document & {
  webkitFullscreenElement?: Element | null;
  webkitExitFullscreen?: () => void;
};
type WebkitVideo = HTMLVideoElement & { webkitEnterFullscreen?: () => void };

export const isFullscreen = () => {
  const doc = document as WebkitDocument;
  return Boolean(doc.fullscreenElement ?? doc.webkitFullscreenElement);
};

/**
 * プレイヤーの枠ごと全画面にする。video の標準の全画面では、上に重ねた字幕の canvas と操作部が消えるため。
 * iPhone は要素の全画面に対応していないので、video の全画面にする（字幕は文字だけを TextTrack で出す。nativeCaptions.ts）。
 */
export const toggleFullscreen = (target: HTMLElement) => {
  const doc = document as WebkitDocument;
  if (doc.fullscreenElement) return void doc.exitFullscreen().catch(() => {});
  if (doc.webkitFullscreenElement) return doc.webkitExitFullscreen?.();

  const element = target as WebkitElement;
  if (element.requestFullscreen) return void element.requestFullscreen().catch(() => {});
  if (element.webkitRequestFullscreen) return element.webkitRequestFullscreen();
  target.querySelector<WebkitVideo>('video')?.webkitEnterFullscreen?.();
};

/** 全画面になっているか（全画面の出入りで描き直す） */
export const useIsFullscreen = () => {
  const [fullscreen, setFullscreen] = useState(false);
  useEffect(() => {
    const update = () => setFullscreen(isFullscreen());
    document.addEventListener('fullscreenchange', update);
    document.addEventListener('webkitfullscreenchange', update);
    return () => {
      document.removeEventListener('fullscreenchange', update);
      document.removeEventListener('webkitfullscreenchange', update);
    };
  }, []);
  return fullscreen;
};

/** iPhone の全画面を閉じたとき、これ以内に止まっていたら閉じたことによる一時停止とみなす */
const RESUME_WINDOW_MS = 1000;

/**
 * iPhone の video の全画面は、閉じると勝手に一時停止する。
 * 閉じたのと前後して止まったら、それは閉じたことによる一時停止なので再生し直す
 * （pause と webkitendfullscreen のどちらが先に来ても効くようにする）
 */
export const useResumeAfterIosFullscreen = (video: HTMLVideoElement) => {
  useEffect(() => {
    let pausedAt = Number.NEGATIVE_INFINITY;
    let endedAt = Number.NEGATIVE_INFINITY;
    const resume = () => void video.play().catch(() => {});
    const onPause = () => {
      pausedAt = performance.now();
      if (pausedAt - endedAt < RESUME_WINDOW_MS) resume();
    };
    const onEnd = () => {
      endedAt = performance.now();
      if (video.paused && endedAt - pausedAt < RESUME_WINDOW_MS) resume();
    };
    video.addEventListener('pause', onPause);
    video.addEventListener('webkitendfullscreen', onEnd);
    return () => {
      video.removeEventListener('pause', onPause);
      video.removeEventListener('webkitendfullscreen', onEnd);
    };
  }, [video]);
};
