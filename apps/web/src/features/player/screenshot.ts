/**
 * プレイヤーのスクリーンショット。映像のいまのフレームに、出している字幕（aribb24.js の canvas）を重ねて PNG にする。
 * 実況コメントは HTML の文字なので入れない
 */

import { t } from '../../i18n/index.ts';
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

/** 映像のいまのフレームと、video と同じ枠に重なっている字幕の canvas を PNG にする */
export const captureFrame = (video: HTMLVideoElement): Promise<Blob> => {
  const width = video.videoWidth;
  const height = video.videoHeight;
  if (!width || !height) return Promise.reject(new Error(t('player.screenshot.noVideo')));
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext('2d');
  if (!context) return Promise.reject(new Error(t('player.screenshot.cannotCreate')));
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
      else reject(new Error(t('player.screenshot.cannotCreate')));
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
