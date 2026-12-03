import { HlsVideo } from './HlsVideo.tsx';
import type { PlaybackSource } from './session.ts';
import { usePlaybackSession } from './usePlaybackSession.ts';

type Props = {
  source: PlaybackSource;
  sourceKey: string;
  quality: string;
  onTimeUpdate?: (currentTime: number) => void;
};

/** セッションを開始して、準備ができたら HLS を再生する */
export const SessionPlayer = ({ source, sourceKey, quality, onTimeUpdate }: Props) => {
  const session = usePlaybackSession(source, sourceKey, quality);

  return (
    <div className="player">
      {session.status === 'ready' ? (
        <HlsVideo
          src={session.playlistUrl}
          fromStart={source.kind === 'recorded'}
          onTimeUpdate={onTimeUpdate}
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
