/**
 * プレイヤーのスクリーンショット。映像のいまのフレームに、出している字幕（aribb24.js の canvas）を重ねて PNG にする。
 * 実況コメントは HTML の文字なので入れない
 */

import { pad2 } from '../../lib/format.ts';

/** 保存するファイル名。撮った日時にする（例: screenshot-20261206-153012.png） */
export const screenshotFileName = (at: Date) =>
  `screenshot-${at.getFullYear()}${pad2(at.getMonth() + 1)}${pad2(at.getDate())}-${pad2(at.getHours())}${pad2(at.getMinutes())}${pad2(at.getSeconds())}.png`;

/**
 * スクリーンショットの途中経過。保存（画像ができたとき）とコピーの結果は別々に届く。
 * - saved: 画像ができて保存した。copying はクリップボードへのコピーも始めたか、unavailable はコピーできない理由
 * - captureFailed: 画像を作れなかった
 * - copied / copyFailed: クリップボードへのコピーの結果
 */
export type ScreenshotStep =
  | { step: 'saved'; copying: boolean; unavailable?: string }
  | { step: 'captureFailed'; error: unknown }
  | { step: 'copied' }
  | { step: 'copyFailed' };

/** 途中経過ごとに出すメッセージ。コピーも始めたときは、保存では出さずにコピーの結果で出す（undefined） */
export const screenshotMessage = (s: ScreenshotStep): string | undefined => {
  switch (s.step) {
    case 'saved':
      if (s.unavailable)
        return `スクリーンショットを保存しました（コピーできません: ${s.unavailable}）`;
      return s.copying ? undefined : 'スクリーンショットを保存しました';
    case 'captureFailed':
      return `スクリーンショットを撮れません: ${s.error instanceof Error ? s.error.message : s.error}`;
    case 'copied':
      return 'スクリーンショットを保存し、クリップボードにコピーしました';
    case 'copyFailed':
      return 'スクリーンショットを保存しました（クリップボードにはコピーできませんでした）';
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
    return 'HTTPS で開いていないので、ブラウザがクリップボードへの画像のコピーを許可しません。';
  }
  if (!env.hasClipboardItem || !env.hasClipboardWrite) {
    return 'このブラウザはクリップボードへの画像のコピーに対応していません。';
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

/** 映像のいまのフレームと、video と同じ枠に重なっている字幕の canvas を PNG にする */
export const captureFrame = (video: HTMLVideoElement): Promise<Blob> => {
  const width = video.videoWidth;
  const height = video.videoHeight;
  if (!width || !height) return Promise.reject(new Error('まだ映像が出ていません'));
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext('2d');
  if (!context) return Promise.reject(new Error('画像を作れません'));
  context.drawImage(video, 0, 0, width, height);
  // 字幕は video の親に重ねた canvas に描かれている。隠しているものは入れない
  for (const layer of video.parentElement?.querySelectorAll(':scope > canvas') ?? []) {
    if (!(layer instanceof HTMLCanvasElement) || layer.width === 0 || layer.height === 0) continue;
    const style = getComputedStyle(layer);
    if (style.display === 'none' || style.visibility === 'hidden') continue;
    context.drawImage(layer, 0, 0, width, height);
  }
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error('画像を作れません'));
    }, 'image/png');
  });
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
