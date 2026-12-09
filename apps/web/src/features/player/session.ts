/**
 * 再生セッション。画面はこのインターフェイスだけを使い、どのサーバーが変換するかを知らない。
 */
/** 主音声か副音声か（二か国語放送や解説放送） */
export type AudioTrack = 'main' | 'sub';

export type PlaybackSource =
  | {
      kind: 'live';
      channelId: number;
      audio: AudioTrack;
      /** トップページで流しておく再生。チューナーが足りなければ視聴に譲り、視聴者として数えない */
      ambient?: boolean;
    }
  | {
      kind: 'recorded';
      videoFileId: number;
      /** 再生開始位置（秒） */
      position: number;
      audio: AudioTrack;
      /** 録画中のファイルを、伸びなくなるまで追いかけて再生する */
      follow?: boolean;
    };

/** ライブの受信状況（直近 10 秒） */
export type Signal = {
  packets: number;
  /** パケットの欠けとエラーの数 */
  errors: number;
  /** 最後にデータが届いてからの秒数 */
  idleSeconds: number;
};

export type PlaybackSession = {
  /** hls.js か video 要素に渡す m3u8 の URL */
  playlistUrl: string;
  /** 録画の実際の開始位置（秒）。バイト位置で読み始めるので、指定した位置と少しずれる */
  startPosition: number;
  /** データ放送（BML）の表示に要るパケットを流す URL。ライブだけ */
  datacastUrl?: string;
  stop: () => Promise<void>;
};

export type StartSession = (options: {
  source: PlaybackSource;
  /** 画質の名前（720p など） */
  quality: string;
  signal: AbortSignal;
  /** 再生中に止まったとき（録画に割り込まれた、サーバーが再起動したなど） */
  onFailure: (error: Error) => void;
  /** ライブの受信状況が届いたとき（heartbeat ごと） */
  onSignal?: (signal: Signal) => void;
}) => Promise<PlaybackSession>;

export const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    signal.throwIfAborted();
    const id = setTimeout(resolve, ms);
    signal.addEventListener(
      'abort',
      () => {
        clearTimeout(id);
        reject(signal.reason);
      },
      { once: true },
    );
  });

/** タブを閉じたときも止める（通常の fetch はページ破棄で中断されるので keepalive を使う） */
export const stopOnPageHide = (url: string) => {
  const handler = () => {
    void fetch(url, { method: 'DELETE', keepalive: true });
  };
  window.addEventListener('pagehide', handler);
  return () => window.removeEventListener('pagehide', handler);
};
