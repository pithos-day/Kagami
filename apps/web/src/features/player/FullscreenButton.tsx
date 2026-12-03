import type { RefObject } from 'react';

type WebkitElement = HTMLElement & { webkitRequestFullscreen?: () => void };
type WebkitDocument = Document & {
  webkitFullscreenElement?: Element | null;
  webkitExitFullscreen?: () => void;
};
type WebkitVideo = HTMLVideoElement & { webkitEnterFullscreen?: () => void };

/**
 * プレイヤーの枠ごと全画面にする。video の標準の全画面では、上に重ねた字幕の canvas が消えるため。
 * iPhone は要素の全画面に対応していないので、video の全画面にする（このときは字幕が出ない）。
 */
const toggleFullscreen = (target: HTMLElement) => {
  const doc = document as WebkitDocument;
  if (doc.fullscreenElement) return void doc.exitFullscreen().catch(() => {});
  if (doc.webkitFullscreenElement) return doc.webkitExitFullscreen?.();

  const element = target as WebkitElement;
  if (element.requestFullscreen) return void element.requestFullscreen().catch(() => {});
  if (element.webkitRequestFullscreen) return element.webkitRequestFullscreen();
  target.querySelector<WebkitVideo>('video')?.webkitEnterFullscreen?.();
};

export const FullscreenButton = ({ target }: { target: RefObject<HTMLElement | null> }) => (
  <button
    type="button"
    onClick={() => {
      if (target.current) toggleFullscreen(target.current);
    }}
  >
    全画面
  </button>
);
