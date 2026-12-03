import { HlsVideo } from './HlsVideo.tsx';
import type { PlaybackSource } from './session.ts';
import { usePlaybackSession } from './usePlaybackSession.ts';

type Props = {
  source: PlaybackSource;
  sourceKey: string;
  mode: number;
  onTimeUpdate?: (currentTime: number) => void;
};

/** セッションを開始して、準備ができたら HLS を再生する */
export const SessionPlayer = ({ source, sourceKey, mode, onTimeUpdate }: Props) => {
  const session = usePlaybackSession(source, sourceKey, mode);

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
            <p>ストリームを準備しています…</p>
          )}
        </div>
      )}
    </div>
  );
};
