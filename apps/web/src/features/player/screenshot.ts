/**
 * プレイヤーのスクリーンショット。映像のいまのフレームに、表示している字幕（aribb24.js の canvas）・
 * 実況コメント（HTML の文字）・放送時刻の時計を重ねて PNG にする
 */

import { t } from '../../i18n/index.ts';
import { drawClock } from '../../lib/broadcastClock.ts';
import { pad2 } from '../../lib/format.ts';

/** 保存するファイル名。撮った日時にする（例: screenshot-20261206-153012.png） */
export const screenshotFileName = (at: Date) =>
  `screenshot-${at.getFullYear()}${pad2(at.getMonth() + 1)}${pad2(at.getDate())}-${pad2(at.getHours())}${pad2(at.getMinutes())}${pad2(at.getSeconds())}.png`;

/**
 * スクリーンショットを撮った結果。保存は画像ができたらすぐ行い、コピーの結果はそのあとで合わせる。
 * copy は、off: 設定でオフ、unavailable: このブラウザ・開き方ではコピーできない、copied / failed: コピーを試した結果
 */
export type ScreenshotOutcome =
  | { saved: false; error: unknown }
  | { saved: true; copy: 'off' | 'copied' | 'failed' }
  | { saved: true; copy: 'unavailable'; reason: string };

/** 撮った結果から、プレイヤーに出すメッセージを選ぶ。撮れなかったときは、コピーの結果があっても保存したとは出さない */
export const screenshotMessage = (outcome: ScreenshotOutcome): string => {
  if (!outcome.saved) {
    const reason = outcome.error instanceof Error ? outcome.error.message : String(outcome.error);
    return t('player.screenshot.failed', { reason });
  }
  switch (outcome.copy) {
    case 'off':
      return t('player.screenshot.saved');
    case 'copied':
      return t('player.screenshot.copied');
    case 'failed':
      return t('player.screenshot.copyFailed');
    case 'unavailable':
      return t('player.screenshot.copyUnavailable', { reason: outcome.reason });
  }
};

/**
 * 画像をクリップボードにコピーできないときの理由。コピーできれば undefined。
 * Clipboard API の画像の書き込みは、HTTPS（か localhost）で開いたときだけ使える
 */
export const clipboardImageUnavailableReason = (env: {
  isSecureContext: boolean;
  hasClipboardItem: boolean;
  hasClipboardWrite: boolean;
}) => {
  if (!env.isSecureContext) {
    return t('player.clipboard.insecure');
  }
  if (!env.hasClipboardItem || !env.hasClipboardWrite) {
    return t('player.clipboard.unsupported');
  }
  return undefined;
};

/** いまのブラウザでの clipboardImageUnavailableReason */
export const clipboardImageUnavailable = () =>
  clipboardImageUnavailableReason({
    isSecureContext: window.isSecureContext,
    hasClipboardItem: typeof ClipboardItem !== 'undefined',
    hasClipboardWrite: typeof navigator.clipboard?.write === 'function',
  });

/** 要素のある window で読んだスタイル（ピクチャー イン ピクチャーの小窓の中の要素もある） */
const styleOf = (el: Element) => (el.ownerDocument.defaultView ?? window).getComputedStyle(el);

type Rect = { left: number; top: number; width: number; height: number };

/**
 * video 要素の枠（box）の中で、映像が実際に映っている部分。
 * 映像は縦横比を保って枠に収める（object-fit: contain）ので、全画面などでは上下か左右に黒い帯ができる
 */
export const videoContentRect = (box: Rect, videoWidth: number, videoHeight: number): Rect => {
  if (!videoWidth || !videoHeight || !box.width || !box.height) return box;
  const scale = Math.min(box.width / videoWidth, box.height / videoHeight);
  const width = videoWidth * scale;
  const height = videoHeight * scale;
  return {
    left: box.left + (box.width - width) / 2,
    top: box.top + (box.height - height) / 2,
    width,
    height,
  };
};

/** 画面の上の位置（CSS ピクセル）を、映像の画素の位置に直す */
export const toFramePoint = (
  content: Rect,
  frame: { width: number; height: number },
  x: number,
  y: number,
) => ({
  x: ((x - content.left) / content.width) * frame.width,
  y: ((y - content.top) / content.height) * frame.height,
  scale: frame.width / content.width,
});

/** スクリーンショットに重ねるもの。どれもプレイヤーで表示しているときだけ渡す */
export type FrameOverlays = {
  captions: boolean;
  comments: boolean;
  /** 時計に出す放送時刻（Unix ミリ秒） */
  clock?: number;
};

/** 映像のいまのフレームに、overlays で指定したものを重ねて PNG にする */
export const captureFrame = (
  video: HTMLVideoElement,
  overlays: FrameOverlays = { captions: true, comments: false },
): Promise<Blob> => {
  const width = video.videoWidth;
  const height = video.videoHeight;
  if (!width || !height) return Promise.reject(new Error(t('player.screenshot.noVideo')));
  const canvas = video.ownerDocument.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext('2d');
  if (!context) return Promise.reject(new Error(t('player.screenshot.cannotCreate')));
  context.drawImage(video, 0, 0, width, height);
  // 字幕は video の親に重ねた canvas に描かれている。隠しているものは入れない
  if (overlays.captions) {
    for (const layer of video.parentElement?.querySelectorAll(':scope > canvas') ?? []) {
      if (!(layer instanceof HTMLCanvasElement) || layer.width === 0 || layer.height === 0) {
        continue;
      }
      const style = styleOf(layer);
      if (style.display === 'none' || style.visibility === 'hidden') continue;
      context.drawImage(layer, 0, 0, width, height);
    }
  }
  if (overlays.comments) drawComments(context, video);
  if (overlays.clock !== undefined) drawClock(context, overlays.clock, width, height);
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error(t('player.screenshot.cannotCreate')));
    }, 'image/png');
  });
};

/** 流れている実況コメント（CommentLayer の .jikkyo-comment）を、画面に見えている位置のまま描く */
const drawComments = (context: CanvasRenderingContext2D, video: HTMLVideoElement) => {
  const player = video.closest('.player');
  if (!player) return;
  const content = videoContentRect(
    video.getBoundingClientRect(),
    video.videoWidth,
    video.videoHeight,
  );
  const frame = { width: video.videoWidth, height: video.videoHeight };
  for (const el of player.querySelectorAll<HTMLElement>('.jikkyo-comment')) {
    const style = styleOf(el);
    const layerOpacity = Number(el.parentElement ? styleOf(el.parentElement).opacity : '1');
    const rect = el.getBoundingClientRect();
    const { x, y, scale } = toFramePoint(content, frame, rect.left, rect.top);
    const fontSize = Number.parseFloat(style.fontSize) * scale;
    const lineHeight = fontSize * 1.2;
    context.save();
    context.globalAlpha = Number.isFinite(layerOpacity) ? layerOpacity : 1;
    context.font = `${style.fontWeight} ${fontSize}px ${style.fontFamily}`;
    context.textBaseline = 'middle';
    context.lineJoin = 'round';
    context.lineWidth = Math.max(1.5, fontSize * 0.08);
    context.strokeStyle = 'rgb(0 0 0 / 0.8)';
    context.fillStyle = style.color;
    const lines = (el.textContent ?? '').split('\n');
    lines.forEach((line, i) => {
      const lineY = y + lineHeight * (i + 0.5);
      context.strokeText(line, x, lineY);
      context.fillText(line, x, lineY);
    });
    context.restore();
  }
};

/** 画像をファイルとして保存する */
export const downloadImage = (blob: Blob, fileName: string) => {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
};

/**
 * 画像をクリップボードにコピーする。押した操作の中で write を呼ぶ必要がある（Safari）ので、
 * 画像はできあがる前の Promise のまま渡す
 */
export const copyImage = (blob: Promise<Blob>) =>
  navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })]);
