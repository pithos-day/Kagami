/** ARIB 字幕の表示。transcoder が HLS に載せた ID3 timed metadata を aribb24.js で canvas に描く */
export type Captions = {
  setVisible: (visible: boolean) => void;
  destroy: () => void;
};

/**
 * video 要素の親要素に字幕の canvas を重ねる（親は position: relative にしておく）。
 * hls.js でも iOS のネイティブ再生でも、ID3 は video の textTracks（metadata）に届くので同じ方法で拾える。
 */
export const attachCaptions = async (video: HTMLVideoElement): Promise<Captions> => {
  // aribb24.js は大きいので、字幕を出すときだけ読み込む
  const { CanvasMainThreadRenderer, Controller, HLSFeeder } = await import('aribb24.js');
  const controller = new Controller();
  const feeder = new HLSFeeder();
  const renderer = new CanvasMainThreadRenderer();
  controller.attachFeeder(feeder);
  controller.attachRenderer(renderer);
  controller.attachMedia(video);
  feeder.attachMedia(video);

  return {
    setVisible: (visible) => (visible ? controller.show() : controller.hide()),
    destroy: () => {
      feeder.destroy();
      controller.detachMedia();
      controller.detachFeeder();
      controller.detachRenderer(renderer);
      renderer.destroy();
    },
  };
};
