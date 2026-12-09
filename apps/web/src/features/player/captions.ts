/**
 * ARIB 字幕と文字スーパーの表示。transcoder が HLS に載せた ID3 timed metadata、
 * または保存用の mp4 と別に残した同じデータを、aribb24.js で canvas に描く
 */
import { t } from '../../i18n/index.ts';
import { attachNativeCaptions } from './nativeCaptions.ts';
import { VIDEO_OVERLAY_ATTR } from './videoOverlay.ts';

export type Captions = {
  setVisible: (visible: boolean) => void;
  destroy: () => void;
};

type Feeder = import('aribb24.js').HLSFeeder | import('aribb24.js').MPEGTSFeeder;

/**
 * video 要素の親要素に字幕と文字スーパーの canvas を重ねる（親は position: relative にしておく）。
 * 1 つの feeder は字幕か文字スーパーのどちらかしか受け取らないので、それぞれ用意して重ねる
 */
const attachLayers = async (
  video: HTMLVideoElement,
  makeFeeder: (aribb24: typeof import('aribb24.js'), type: 'Caption' | 'Superimpose') => Feeder,
): Promise<Captions> => {
  // aribb24.js は大きいので、字幕を出すときだけ読み込む
  const aribb24 = await import('aribb24.js');
  // canvas は video に重ねる層にまとめて置く（データ放送で映像を縮めるとき、一緒に動かせるように）
  const overlay = document.createElement('div');
  overlay.setAttribute(VIDEO_OVERLAY_ATTR, '');
  overlay.style.cssText = 'position: absolute; inset: 0; pointer-events: none;';
  video.parentElement?.append(overlay);
  const layers = (['Caption', 'Superimpose'] as const).map((type) => {
    const controller = new aribb24.Controller();
    const feeder = makeFeeder(aribb24, type);
    const renderer = new aribb24.CanvasMainThreadRenderer();
    controller.attachFeeder(feeder);
    controller.attachRenderer(renderer);
    controller.attachMedia(video, overlay);
    // HLS の feeder は video の textTracks から自分で拾う（元の順番どおり、controller の後に付ける）
    if (feeder instanceof aribb24.HLSFeeder) feeder.attachMedia(video);
    return { controller, feeder, renderer };
  });
  // iPhone の video の全画面では canvas が消えるので、同じ字幕を文字だけで TextTrack にも載せる
  const native = attachNativeCaptions(
    video,
    layers.map(({ feeder }) => feeder),
    () => new aribb24.TextRenderer(),
  );

  return {
    setVisible: (visible) => {
      for (const { controller } of layers) {
        if (visible) controller.show();
        else controller.hide();
      }
      native.setVisible(visible);
    },
    destroy: () => {
      native.destroy();
      for (const { controller, feeder, renderer } of layers) {
        feeder.destroy();
        controller.detachMedia();
        controller.detachFeeder();
        controller.detachRenderer(renderer);
        renderer.destroy();
      }
      overlay.remove();
    },
  };
};

/**
 * HLS に載った字幕を出す。
 * hls.js でも iOS のネイティブ再生でも、ID3 は video の textTracks（metadata）に届くので同じ方法で拾える
 */
export const attachCaptions = (video: HTMLVideoElement) =>
  attachLayers(video, ({ HLSFeeder }, type) => new HLSFeeder({ receive: { type } }));

/** 保存した字幕のデータ（server の captions.json）。t は再生位置（秒）、d は ID3 タグ（base64） */
type StoredCaption = { t: number; d: string };

/**
 * エンコード済みの mp4 に、別に保存した字幕を出す。
 * 全部を最初に渡しておく（aribb24.js はシークしても渡したデータを残し、その位置の字幕から描き直す）
 */
export const attachStoredCaptions = async (
  video: HTMLVideoElement,
  url: string,
): Promise<Captions> => {
  const res = await fetch(url);
  if (!res.ok) throw new Error(t('player.captions.loadFailed', { status: res.status }));
  // t() と名前がぶつからないよう、再生位置は position と呼ぶ
  const stored = ((await res.json()) as StoredCaption[]).map(({ t: position, d }) => ({
    position,
    data: Uint8Array.from(atob(d), (c) => c.charCodeAt(0)),
  }));
  return attachLayers(video, ({ MPEGTSFeeder }, type) => {
    const feeder = new MPEGTSFeeder({ receive: { type } });
    for (const { position, data } of stored) feeder.feedID3(data, position);
    return feeder;
  });
};
