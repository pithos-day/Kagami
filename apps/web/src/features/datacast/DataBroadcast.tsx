import { useEffect, useRef } from 'react';
import { type AribKeyCode, BMLBrowser, keyCodeToAribKey } from 'web-bml';
import { VIDEO_OVERLAY_ATTR } from '../player/videoOverlay.ts';
import { createAutoDataButton } from './autoDataButton.ts';
import { type DatacastStatus, hasDataBroadcast } from './availability.ts';
import { registerBmlFonts } from './bmlFonts.ts';
import { type PlaneRect, pictureRect, planeTransform, type Resolution } from './videoPlane.ts';
import type { WorkerRequest, WorkerResponse } from './workerProtocol.ts';

type Props = {
  /** データ放送のパケットを流す URL（セッションごと） */
  url: string;
  video: HTMLVideoElement;
  /** 音を出している要素。データ放送の効果音の音量をこれに合わせる */
  sound: HTMLMediaElement;
  onStatus: (status: DatacastStatus) => void;
};

/** BML の文書の既定の大きさ（load で文書の大きさが分かるまで） */
const DEFAULT_RESOLUTION: Resolution = { width: 960, height: 540 };

/** リモコンの d ボタン */
// AribKeyCode は型だけが公開されているので、キーの名前から引く
const DATA_BUTTON = keyCodeToAribKey('d') as AribKeyCode;

/**
 * データ放送（BML）を映像に重ねて表示する。出しているあいだだけ置く（置くと受信を始め、外すと止める）。
 *
 * web-bml は映像を文書の中に置こうとするが、video は React が持っているので動画像プレーンモードにして、
 * 文書が映像を置く場所（videochanged）に合わせて video を transform で縮めて動かす。
 * 映像に重ねる層（字幕・実況コメント）も同じように動かし、映像の枠の中に収める。
 * 操作（リモコン）はまだないので、文書の上のクリックは操作部に通す
 */
export const DataBroadcast = ({ url, video, sound, onStatus }: Props) => {
  const layerRef = useRef<HTMLDivElement>(null);
  const gainRef = useRef<GainNode>(undefined);
  const onStatusRef = useRef(onStatus);
  onStatusRef.current = onStatus;

  useEffect(() => {
    const layer = layerRef.current;
    if (!layer) return;
    registerBmlFonts();

    // attachShadow は 1 つの要素に 1 回しかできないので、置くたびに作る
    const host = document.createElement('div');
    host.style.transformOrigin = '0 0';
    layer.append(host);
    // 効果音（ボタンの音など）は web-bml が AudioContext で鳴らす。そのままでは最大の音量で鳴るので、
    // プレイヤーの音量とミュートに合わせる gain を通す
    const audio = new AudioContext();
    const gain = audio.createGain();
    gain.connect(audio.destination);
    gainRef.current = gain;
    const bml = new BMLBrowser({
      containerElement: host,
      // 動画像プレーンモードでは映像の場所の目印になるだけ
      mediaElement: document.createElement('div'),
      videoPlaneModeEnabled: true,
      audioNodeProvider: { getAudioDestinationNode: () => gain },
      storagePrefix: 'kagami.bml.',
      showErrorMessage: (title, message, code) =>
        console.warn('データ放送のエラー', title, message, code),
    });

    // 外したあとに web-bml のイベントが来ても、video を動かさない
    let disposed = false;
    let resolution = DEFAULT_RESOLUTION;
    let plane: PlaneRect | undefined;
    let invisible = true;

    // video と、video に重ねる層（字幕・実況コメント）。層は付け外しされるので、そのつど探す
    const planeTargets = () => [
      video,
      ...(video.parentElement?.querySelectorAll<HTMLElement>(`:scope > [${VIDEO_OVERLAY_ATTR}]`) ??
        []),
    ];
    const resetTargets = () => {
      for (const target of planeTargets()) {
        target.style.transform = '';
        target.style.transformOrigin = '';
      }
    };

    // 層と video を、いまの video の大きさ・文書の大きさ・映像の置き場所に合わせる
    const layout = () => {
      if (disposed) return;
      const picture = pictureRect(video.clientWidth, video.clientHeight);
      layer.style.left = `${video.offsetLeft + picture.left}px`;
      layer.style.top = `${video.offsetTop + picture.top}px`;
      layer.style.width = `${picture.width}px`;
      layer.style.height = `${picture.height}px`;
      host.style.width = `${resolution.width}px`;
      host.style.height = `${resolution.height}px`;
      host.style.transform = `scale(${picture.width / resolution.width}, ${picture.height / resolution.height})`;
      host.style.visibility = invisible ? 'hidden' : '';
      const transform = invisible ? undefined : planeTransform(picture, resolution, plane);
      // 起点は映像の左上。重ねる層は video と位置がずれていても、同じ点を起点にする
      for (const target of planeTargets()) {
        target.style.transformOrigin = transform
          ? `${video.offsetLeft + picture.left - target.offsetLeft}px ${video.offsetTop + picture.top - target.offsetTop}px`
          : '';
        target.style.transform = transform ?? '';
      }
    };
    const resize = new ResizeObserver(layout);
    resize.observe(video);
    // 字幕や実況コメントを出したら、その層も動かす
    const overlays = new MutationObserver(layout);
    if (video.parentElement) overlays.observe(video.parentElement, { childList: true });
    layout();

    const press = () => {
      bml.content.processKeyDown(DATA_BUTTON);
      bml.content.processKeyUp(DATA_BUTTON);
    };
    // 開いたらデータ放送が見えるように、d ボタンを 1 回押す（どの文書で押すかは autoDataButton.ts）
    const auto = createAutoDataButton(press);
    bml.addEventListener('load', (event) => {
      resolution = event.detail.resolution;
      layout();
      auto.onLoad();
    });
    bml.addEventListener('invisible', (event) => {
      invisible = event.detail;
      auto.onInvisible(invisible);
      layout();
    });
    bml.addEventListener('videochanged', (event) => {
      plane = event.detail.clientRect;
      layout();
    });

    const worker = new Worker(new URL('./datacast.worker.ts', import.meta.url), {
      type: 'module',
    });
    worker.onmessage = ({ data }: MessageEvent<WorkerResponse>) => {
      switch (data.type) {
        case 'bml':
          if (data.message.type === 'pmt') {
            onStatusRef.current({
              kind: 'received',
              hasData: hasDataBroadcast(data.message.components),
            });
          }
          bml.emitMessage(data.message);
          break;
        case 'unavailable':
          onStatusRef.current({ kind: 'unavailable', error: data.error });
          break;
        case 'error':
          console.warn('データ放送の受信が切れました', data.error);
          break;
      }
    };
    worker.postMessage({ type: 'start', url } satisfies WorkerRequest);
    onStatusRef.current({ kind: 'waiting' });

    return () => {
      disposed = true;
      auto.dispose();
      worker.terminate();
      resize.disconnect();
      overlays.disconnect();
      // 文書を閉じて、文書のタイマー（setInterval）を止めてから片付ける。destroy はタイマーを止めない
      void bml.content.exitDocument().finally(() => {
        bml.destroy();
        void audio.close();
      });
      gainRef.current = undefined;
      host.remove();
      resetTargets();
    };
  }, [url, video]);

  // 音量とミュートに合わせる。副音声に切り替えると音を出す要素が変わるので、BML を作り直さずに付け替える
  // biome-ignore lint/correctness/useExhaustiveDependencies: url と video で gain を作り直したときも合わせ直す
  useEffect(() => {
    const update = () => {
      if (gainRef.current) gainRef.current.gain.value = sound.muted ? 0 : sound.volume;
    };
    update();
    sound.addEventListener('volumechange', update);
    return () => sound.removeEventListener('volumechange', update);
  }, [sound, url, video]);

  // 操作部（PlayerControls）より下、映像より上に重ねる
  return <div ref={layerRef} className="pointer-events-none absolute overflow-hidden" />;
};
