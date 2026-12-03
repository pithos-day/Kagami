/**
 * 再生セッション。画面はこのインターフェイスだけを使い、どのサーバーが変換するかを知らない。
 * 今は EPGStation のストリーミング機能を使い、あとで自作の transcoder に差し替える。
 */
export type PlaybackSource =
  | { kind: 'live'; channelId: number }
  | { kind: 'recorded'; videoFileId: number /** 再生開始位置（秒） */; position: number };

export type PlaybackSession = {
  /** hls.js か video 要素に渡す m3u8 の URL */
  playlistUrl: string;
  stop: () => Promise<void>;
};

export type StartSession = (
  source: PlaybackSource,
  /** 画質の番号 */
  mode: number,
  signal: AbortSignal,
) => Promise<PlaybackSession>;
