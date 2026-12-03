import { useState } from 'react';
import { useHlsModes, useVideoDuration } from '../../api/epgstation/queries.ts';
import { ModeSelect } from '../player/ModeSelect.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';

type VideoFile = { id: number; type: 'ts' | 'encoded' };

const formatClock = (seconds: number) => {
  const s = Math.floor(seconds);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${h}:${pad(m)}:${pad(s % 60)}`;
};

/** エンコード済みの mp4 はそのまま再生し、TS は HLS に変換して再生する */
export const RecordedPlayer = ({ file }: { file: VideoFile }) =>
  file.type === 'encoded' ? (
    <div className="player">
      <video
        className="player-video"
        src={`/api/epg/videos/${file.id}`}
        controls
        playsInline
        autoPlay
      >
        <track kind="captions" />
      </video>
    </div>
  ) : (
    <TsPlayer videoFileId={file.id} />
  );

/**
 * TS の HLS 変換は開始位置を指定して始めるので、変換済みの範囲より先へは video のシークで飛べない。
 * 下のスライダーで位置を選んだら、その位置から変換し直す。
 */
const TsPlayer = ({ videoFileId }: { videoFileId: number }) => {
  const modes = useHlsModes('recorded');
  const duration = useVideoDuration(videoFileId);
  const [mode, setMode] = useState(0);
  const [position, setPosition] = useState(0);
  const [elapsed, setElapsed] = useState(0);
  const [dragging, setDragging] = useState<number>();
  const current = dragging ?? position + elapsed;

  if (modes.length === 0) {
    return <p className="error">EPGStation の設定で録画の HLS が有効になっていません。</p>;
  }

  return (
    <div>
      <SessionPlayer
        source={{ kind: 'recorded', videoFileId, position }}
        sourceKey={`recorded:${videoFileId}:${position}`}
        mode={mode}
        onTimeUpdate={setElapsed}
      />
      <div className="player-controls">
        <span className="list-meta">{formatClock(current)}</span>
        <input
          type="range"
          className="player-seek"
          min={0}
          max={duration.data ?? 0}
          step={1}
          value={current}
          aria-label="再生位置"
          onChange={(e) => setDragging(Number(e.target.value))}
          onPointerUp={() => {
            if (dragging === undefined) return;
            setPosition(dragging);
            setElapsed(0);
            setDragging(undefined);
          }}
          onKeyUp={() => {
            if (dragging === undefined) return;
            setPosition(dragging);
            setElapsed(0);
            setDragging(undefined);
          }}
        />
        <span className="list-meta">{duration.data ? formatClock(duration.data) : ''}</span>
        <ModeSelect modes={modes} value={mode} onChange={setMode} />
      </div>
    </div>
  );
};
