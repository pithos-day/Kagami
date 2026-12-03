/**
 * 再生セッション。画面はこのインターフェイスだけを使い、どのサーバーが変換するかを知らない。
 * 通常は自作の transcoder を使い、URL に ?player=epgstation を付けたときだけ EPGStation のストリーミングを使う。
 */
export type PlaybackSource =
  | { kind: 'live'; channelId: number }
  | { kind: 'recorded'; videoFileId: number /** 再生開始位置（秒） */; position: number };

export type PlaybackSession = {
  /** hls.js か video 要素に渡す m3u8 の URL */
  playlistUrl: string;
  stop: () => Promise<void>;
};

export type StartSession = (options: {
  source: PlaybackSource;
  /** 画質の名前（720p など） */
  quality: string;
  signal: AbortSignal;
  /** 再生中に止まったとき（録画に割り込まれた、サーバーが再起動したなど） */
  onFailure: (error: Error) => void;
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
