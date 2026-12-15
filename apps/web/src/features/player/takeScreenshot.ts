import { screenshotOverlaySetting } from './playerPrefs.ts';
import {
  captureFrame,
  clipboardImageUnavailable,
  copyImage,
  downloadImage,
  type FrameOverlays,
  type ScreenshotOutcome,
  screenshotFileName,
  screenshotMessage,
} from './screenshot.ts';
import { screenshotClipboardEnabled } from './useScreenshotSetting.ts';

/**
 * いまのフレームを PNG で保存する。設定でオンにしていれば、クリップボードにもコピーする。
 * shown はプレイヤーでいま表示しているもので、そのうち設定で重ねるとしたものだけを重ねる。
 * 終わったら、保存・コピーの結果の知らせを onMessage に渡す
 */
export const takeScreenshot = (
  video: HTMLVideoElement,
  shown: FrameOverlays,
  onMessage: (message: string) => void,
) => {
  const copy = screenshotClipboardEnabled();
  const unavailable = copy ? clipboardImageUnavailable() : undefined;
  const overlay = screenshotOverlaySetting.get();
  const image = captureFrame(video, {
    captions: overlay.captions && shown.captions,
    comments: overlay.comments && shown.comments,
    clock: overlay.clock ? shown.clock : undefined,
  });
  // クリップボードへの書き込みは押した操作の中で始める。保存はコピーを待たない
  const copying =
    copy && !unavailable
      ? copyImage(image).then(
          () => 'copied' as const,
          () => 'failed' as const,
        )
      : undefined;
  void image
    .then(
      async (blob): Promise<ScreenshotOutcome> => {
        downloadImage(blob, screenshotFileName(new Date()));
        if (unavailable) return { saved: true, copy: 'unavailable', reason: unavailable };
        return { saved: true, copy: copying ? await copying : 'off' };
      },
      (error: unknown): ScreenshotOutcome => ({ saved: false, error }),
    )
    .then((outcome) => onMessage(screenshotMessage(outcome)));
};
