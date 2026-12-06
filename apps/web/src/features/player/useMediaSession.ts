import { useEffect, useRef } from 'react';

export type MediaInfo = {
  /** 番組名 */
  title: string;
  /** チャンネル名 */
  artist?: string;
  /** サムネイルなどの画像の URL */
  artwork?: string;
};

type Options = {
  info: MediaInfo | undefined;
  seekBy: (seconds: number) => void;
  /** 録画で、再生位置（秒）へ飛ぶ。ライブでは渡さない（OS の再生バーを出さない） */
  seekTo?: (position: number) => void;
  /** 録画で、いまの再生位置と長さ（秒）。ライブでは渡さない */
  position?: () => { position: number; duration: number } | undefined;
};

const ACTIONS: MediaSessionAction[] = ['play', 'pause', 'seekbackward', 'seekforward', 'seekto'];

/** 次の位置の更新を受け付けるか（長さが分からない・範囲外のときは OS に渡さない） */
export const validPositionState = (state: { position: number; duration: number } | undefined) =>
  state !== undefined &&
  Number.isFinite(state.duration) &&
  state.duration > 0 &&
  Number.isFinite(state.position)
    ? { duration: state.duration, position: Math.min(state.duration, Math.max(0, state.position)) }
    : undefined;

/**
 * Media Session API。OS のメディアの操作（ロック画面、キーボードのメディアキー、通知）に番組名を出し、
 * 再生・一時停止・10 秒の移動・録画のシークをプレイヤーに伝える
 */
export const useMediaSession = (video: HTMLVideoElement, options: Options) => {
  const ref = useRef(options);
  ref.current = options;
  const canSeekTo = options.seekTo !== undefined;

  useEffect(() => {
    if (!('mediaSession' in navigator)) return;
    const session = navigator.mediaSession;
    const handle = (action: MediaSessionAction, handler: MediaSessionActionHandler | null) => {
      try {
        session.setActionHandler(action, handler);
      } catch {
        // 対応していない操作は付けない
      }
    };
    handle('play', () => void video.play().catch(() => {}));
    handle('pause', () => video.pause());
    handle('seekbackward', (d) => ref.current.seekBy(-(d.seekOffset ?? 10)));
    handle('seekforward', (d) => ref.current.seekBy(d.seekOffset ?? 10));
    handle(
      'seekto',
      canSeekTo
        ? (d) => {
            if (d.seekTime !== undefined) ref.current.seekTo?.(d.seekTime);
          }
        : null,
    );

    const update = () => {
      session.playbackState = video.paused ? 'paused' : 'playing';
      const state = validPositionState(ref.current.position?.());
      try {
        if (state) session.setPositionState({ ...state, playbackRate: video.playbackRate || 1 });
        else session.setPositionState();
      } catch {
        // 位置を渡せなくても、再生の操作は使える
      }
    };
    const events = ['play', 'pause', 'ratechange', 'seeked', 'loadedmetadata', 'durationchange'];
    for (const name of events) video.addEventListener(name, update);
    update();
    return () => {
      for (const name of events) video.removeEventListener(name, update);
      for (const action of ACTIONS) handle(action, null);
      session.playbackState = 'none';
    };
  }, [video, canSeekTo]);

  const { title, artist, artwork } = options.info ?? {};
  useEffect(() => {
    if (!('mediaSession' in navigator) || title === undefined) return;
    navigator.mediaSession.metadata = new MediaMetadata({
      title,
      artist,
      artwork: artwork ? [{ src: new URL(artwork, location.href).href }] : undefined,
    });
    return () => {
      navigator.mediaSession.metadata = null;
    };
  }, [title, artist, artwork]);
};
