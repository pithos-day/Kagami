import { HlsVideo } from './HlsVideo.tsx';
import type { PlaybackSource } from './session.ts';
import { usePlaybackSession } from './usePlaybackSession.ts';

type Props = {
  source: PlaybackSource;
  sourceKey: string;
  quality: string;
  /** ARIB 字幕を表示するか */
  captions?: boolean;
  /** 再生位置（録画の先頭からの秒） */
  onTimeUpdate?: (position: number) => void;
};

/** セッションを開始して、準備ができたら HLS を再生する */
export const SessionPlayer = ({ source, sourceKey, quality, captions, onTimeUpdate }: Props) => {
  const session = usePlaybackSession(source, sourceKey, quality);

  return (
    <div className="player">
      {session.status === 'ready' ? (
        <HlsVideo
          src={session.playlistUrl}
          fromStart={source.kind === 'recorded'}
          captions={captions}
          onTimeUpdate={(currentTime) => onTimeUpdate?.(session.startPosition + currentTime)}
        />
      ) : (
        <div className="player-placeholder">
          {session.status === 'error' ? (
            <p className="error">{session.error.message}</p>
          ) : (
            <p>変換を準備しています…</p>
          )}
        </div>
      )}
    </div>
  );
};
