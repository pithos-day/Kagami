/**
 * iPhone の video の全画面（webkitEnterFullscreen）にも字幕を出す。
 * 全画面では上に重ねた canvas が消えるので、同じ字幕を文字だけにして video の TextTrack（VTTCue）に載せ、
 * OS のプレイヤーに描かせる。色・位置・外字は出せない（外字は〓になる）。
 * 全画面でないときは canvas の字幕と二重にならないよう、トラックを hidden にしておく
 */
import type { HLSFeeder, TextRenderer } from 'aribb24.js';
import { t } from '../../i18n/index.ts';

type Content = NonNullable<ReturnType<HLSFeeder['content']>>;
type Feeder = { content: (time: number) => Content | null };

export type NativeCaptions = {
  setVisible: (visible: boolean) => void;
  destroy: () => void;
};

/** cue を足し引きする先。テストでは TextTrack の代わりを渡す */
export type CueTrack<Cue> = {
  addCue: (cue: Cue) => void;
  removeCue: (cue: Cue) => void;
};

/** 終わりの時刻が決まっていない字幕の仮の長さ（秒）。次の字幕が来るか消えるときに cue ごと外す */
const OPEN_ENDED_SECONDS = 24 * 60 * 60;

/**
 * 1 つの層（字幕か文字スーパー）でいま出している cue を 1 つだけ持つ。
 * 前と同じ字幕（key が同じ）なら何もしない（文字にするのもやめる）。文字が空なら消すだけにする
 */
export const createCueSlot = <Cue>(
  track: CueTrack<Cue>,
  makeCue: (start: number, end: number, text: string) => Cue,
) => {
  let current: { key: unknown; cue: Cue | undefined } | undefined;

  const clear = () => {
    const cue = current?.cue;
    // 外すのに失敗しても（ブラウザが先に消していたなど）、次の字幕は出せるよう先に忘れる
    current = undefined;
    if (cue === undefined) return;
    try {
      track.removeCue(cue);
    } catch {}
  };

  return {
    show: (key: unknown, start: number, end: number, text: () => string) => {
      if (current?.key === key) return;
      clear();
      const finiteEnd = Number.isFinite(end) && end > start ? end : start + OPEN_ENDED_SECONDS;
      const content = text();
      const cue = content === '' ? undefined : makeCue(start, finiteEnd, content);
      if (cue !== undefined) track.addCue(cue);
      current = { key, cue };
    },
    clear,
  };
};

/** aribb24.js が描くのと同じ字幕を文字にする。行ごとに前後の空白を落とし、空の行は詰める */
export const captionText = (renderer: TextRenderer, content: Content) => {
  renderer.clear();
  // 中の画像（Bitmap）は描いたあとに閉じられるので、canvas の層が使う元のデータは渡さない
  renderer.render(
    structuredClone(content.state),
    structuredClone(content.data),
    structuredClone(content.info),
  );
  const text = renderer
    .getText()
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
    .join('\n');
  renderer.clear();
  return text;
};

type WebkitVideo = HTMLVideoElement & { webkitDisplayingFullscreen?: boolean };

/**
 * 字幕を載せるトラックを作る。addTextTrack のトラックは video から外せず、
 * Safari は hidden にすると cue を捨てることがあるので、hls.js と同じく空の WebVTT を読ませた track 要素を使う
 */
const createTrack = (video: HTMLVideoElement) => {
  const element = document.createElement('track');
  element.kind = 'subtitles';
  element.label = t('player.captions.trackLabel');
  element.srclang = 'ja';
  element.src = 'data:,WEBVTT';
  element.track.mode = 'hidden';
  video.appendChild(element);
  return element;
};

/**
 * feeders（字幕と文字スーパー）の字幕を video の TextTrack に載せる。
 * canvas の描画は requestAnimationFrame で回るが、全画面の間も確実に届く timeupdate で追いかける
 */
export const attachNativeCaptions = (
  video: HTMLVideoElement,
  feeders: Feeder[],
  makeRenderer: () => TextRenderer,
): NativeCaptions => {
  const element = createTrack(video);
  const track = element.track;
  const layers = feeders.map((feeder) => ({
    feeder,
    renderer: makeRenderer(),
    slot: createCueSlot(track, (start, end, text) => new VTTCue(start, end, text)),
  }));
  let visible = false;
  // 全画面かどうかは、イベントの時点で webkitDisplayingFullscreen が変わっているとは限らないのでイベントから持つ
  let fullscreen = (video as WebkitVideo).webkitDisplayingFullscreen === true;

  const sync = () => {
    // 全画面でないとき（CC メニューで消したときも）は作らない。全画面に入ったときに作り直す
    if (track.mode !== 'showing') return;
    const time = video.currentTime;
    for (const { feeder, renderer, slot } of layers) {
      const content = feeder.content(time);
      if (content === null || time >= content.pts + content.duration) slot.clear();
      else
        slot.show(content, content.pts, content.pts + content.duration, () =>
          captionText(renderer, content),
        );
    }
  };
  const clearAll = () => {
    for (const { slot } of layers) slot.clear();
  };
  // 表示の状態が変わったら（全画面の CC メニューで切り替えたときも）、cue を作り直す
  const resync = () => {
    clearAll();
    sync();
  };
  const updateMode = () => {
    track.mode = visible && fullscreen ? 'showing' : 'hidden';
    resync();
  };
  const onBeginFullscreen = () => {
    fullscreen = true;
    updateMode();
  };
  const onEndFullscreen = () => {
    fullscreen = false;
    updateMode();
  };

  video.addEventListener('timeupdate', sync);
  video.addEventListener('seeking', clearAll);
  video.addEventListener('seeked', sync);
  video.addEventListener('webkitbeginfullscreen', onBeginFullscreen);
  video.addEventListener('webkitendfullscreen', onEndFullscreen);
  video.textTracks.addEventListener('change', resync);
  updateMode();

  return {
    setVisible: (next) => {
      visible = next;
      updateMode();
    },
    destroy: () => {
      video.removeEventListener('timeupdate', sync);
      video.removeEventListener('seeking', clearAll);
      video.removeEventListener('seeked', sync);
      video.removeEventListener('webkitbeginfullscreen', onBeginFullscreen);
      video.removeEventListener('webkitendfullscreen', onEndFullscreen);
      video.textTracks.removeEventListener('change', resync);
      clearAll();
      for (const { renderer } of layers) renderer.destroy();
      track.mode = 'hidden';
      element.remove();
    },
  };
};
