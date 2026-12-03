import { useRef, useState } from 'react';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { AudioSelect } from '../player/AudioSelect.tsx';
import { useQualities } from '../player/backend.ts';
import { CaptionsToggle } from '../player/CaptionsToggle.tsx';
import { FullscreenButton } from '../player/FullscreenButton.tsx';
import { QualitySelect } from '../player/QualitySelect.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import type { AudioTrack } from '../player/session.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';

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
 * 下のスライダーで位置を選んだら、その位置から変換し直す。開始位置はバイト位置からの概算なので数秒ずれることがあり、
 * 表示する時刻は transcoder が返す実際の開始位置から数える。
 */
const TsPlayer = ({ videoFileId }: { videoFileId: number }) => {
  const qualities = useQualities();
  const duration = useVideoDuration(videoFileId);
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  const [position, setPosition] = useState(0);
  const [playing, setPlaying] = useState(0);
  const [dragging, setDragging] = useState<number>();
  const [captions, setCaptions] = useCaptionsSetting();
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');
  const current = dragging ?? playing;
  const seek = () => {
    if (dragging === undefined) return;
    setPosition(dragging);
    setPlaying(dragging);
    setDragging(undefined);
  };

  if (quality === undefined) return <p className="muted">読み込み中…</p>;

  return (
    <div>
      <SessionPlayer
        source={{ kind: 'recorded', videoFileId, position, audio }}
        sourceKey={`recorded:${videoFileId}:${position}:${audio}`}
        quality={quality}
        captions={captions}
        ref={playerRef}
        onTimeUpdate={setPlaying}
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
          onPointerUp={seek}
          onKeyUp={seek}
        />
        <span className="list-meta">{duration.data ? formatClock(duration.data) : ''}</span>
        <AudioSelect
          value={audio}
          onChange={(next) => {
            // 音声を変えたら、今の位置から変換し直す
            setPosition(playing);
            setAudio(next);
          }}
        />
        <CaptionsToggle checked={captions} onChange={setCaptions} />
        <FullscreenButton target={playerRef} />
        <QualitySelect names={qualities.names} value={quality} onChange={setSelected} />
      </div>
    </div>
  );
};
