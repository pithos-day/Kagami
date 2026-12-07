/**
 * 再生バーにカーソルを合わせたときに出す、その位置の画像の URL。
 * カーソルを少し動かすたびに画像を作り直さないよう、位置を丸めて同じ URL にする（transcoder とブラウザがキャッシュする）
 */

import type { AudioTrack } from './session.ts';
import type { Range } from './timeline.ts';

/** ライブで見た区間の画像を区切る間隔（HLS のセグメント長と同じ） */
const LIVE_STEP_MS = 2000;
/** 録画は全体をこの数くらいに区切る（短くても 2 秒） */
const RECORDED_STEPS = 300;

/** ライブで見た区間の画像。画質と音声はいま見ているもの（transcoder はこの組で区間を残している） */
export type LivePreview = { channelId: number; quality: string; audio: AudioTrack };

/** 長さ duration 秒の録画で、画像を区切る間隔（秒） */
export const recordedPreviewStep = (duration: number) =>
  Math.max(2, Math.round(duration / RECORDED_STEPS));

/** 録画ファイル（TS か mp4）の position 秒の画像。duration は丸める間隔を決める長さ */
export const recordedPreviewUrl = (videoFileId: number, position: number, duration: number) => {
  const step = recordedPreviewStep(duration);
  const rounded = Math.max(0, Math.floor(position / step) * step);
  return `/api/play/preview/recorded/${videoFileId}?position=${rounded}`;
};

/**
 * ライブの放送時刻 wall の画像。見た区間（received）の外なら undefined。
 * 丸めた時刻が区間の外に出たら（区間の先頭の近く）、丸めずに使う
 */
export const livePreviewUrl = (
  live: LivePreview,
  received: readonly Range[],
  wall: number,
): string | undefined => {
  const inside = (at: number) => received.some((r) => r.from <= at && at < r.to);
  if (!inside(wall)) return undefined;
  const rounded = Math.floor(wall / LIVE_STEP_MS) * LIVE_STEP_MS;
  const at = inside(rounded) ? rounded : Math.round(wall);
  const params = new URLSearchParams({
    at: String(at),
    quality: live.quality,
    audio: live.audio,
  });
  return `/api/play/preview/live/${live.channelId}?${params}`;
};
