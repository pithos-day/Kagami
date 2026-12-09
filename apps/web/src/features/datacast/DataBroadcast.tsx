import { useEffect, useRef } from 'react';
import { type AribKeyCode, BMLBrowser, keyCodeToAribKey } from 'web-bml';
import { createAutoDataButton } from './autoDataButton.ts';
import { type DatacastStatus, hasDataBroadcast } from './availability.ts';
import { registerBmlFonts } from './bmlFonts.ts';
import { type PlaneRect, pictureRect, planeTransform, type Resolution } from './videoPlane.ts';
import type { WorkerRequest, WorkerResponse } from './workerProtocol.ts';

type Props = {
  /** データ放送のパケットを流す URL（セッションごと） */
  url: string;
  video: HTMLVideoElement;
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
 * 操作（リモコン）はまだないので、文書の上のクリックは操作部に通す
 */
export const DataBroadcast = ({ url, video, onStatus }: Props) => {
  const layerRef = useRef<HTMLDivElement>(null);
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
    const bml = new BMLBrowser({
      containerElement: host,
      // 動画像プレーンモードでは映像の場所の目印になるだけ
      mediaElement: document.createElement('div'),
      videoPlaneModeEnabled: true,
      storagePrefix: 'kagami.bml.',
      showErrorMessage: (title, message, code) =>
        console.warn('データ放送のエラー', title, message, code),
    });

    // 外したあとに web-bml のイベントが来ても、video を動かさない
    let disposed = false;
    let resolution = DEFAULT_RESOLUTION;
    let plane: PlaneRect | undefined;
    let invisible = true;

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
      video.style.transformOrigin = transform ? `${picture.left}px ${picture.top}px` : '';
      video.style.transform = transform ?? '';
    };
    const resize = new ResizeObserver(layout);
    resize.observe(video);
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
      // 文書を閉じて、文書のタイマー（setInterval）を止めてから片付ける。destroy はタイマーを止めない
      void bml.content.exitDocument().finally(() => bml.destroy());
      host.remove();
      video.style.transform = '';
      video.style.transformOrigin = '';
    };
  }, [url, video]);

  // 操作部（PlayerControls）より下、映像より上に重ねる
  return <div ref={layerRef} className="pointer-events-none absolute overflow-hidden" />;
};
