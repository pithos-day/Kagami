import { useRef, useState } from 'react';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { useQualities } from '../player/backend.ts';
import { PlayerControls } from '../player/PlayerControls.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import type { AudioTrack } from '../player/session.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import { VideoFilePlayer } from '../player/VideoFilePlayer.tsx';

type VideoFile = { id: number; type: 'ts' | 'encoded' };

/** エンコード済みの mp4 はそのまま再生し、TS は HLS に変換して再生する */
export const RecordedPlayer = ({ file }: { file: VideoFile }) =>
  file.type === 'encoded' ? (
    <VideoFilePlayer src={`/api/epg/videos/${file.id}`} />
  ) : (
    <TsPlayer videoFileId={file.id} />
  );

/**
 * TS の HLS 変換は開始位置を指定して始めるので、変換済みの範囲より先へは video のシークで飛べない。
 * 再生バーで変換済みより先を選んだら、その位置から変換し直す。開始位置はバイト位置からの概算なので数秒ずれることがあり、
 * 表示する時刻は transcoder が返す実際の開始位置から数える。
 */
const TsPlayer = ({ videoFileId }: { videoFileId: number }) => {
  const qualities = useQualities();
  const duration = useVideoDuration(videoFileId);
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  const [position, setPosition] = useState(0);
  const playing = useRef(0);
  const [captions, setCaptions] = useCaptionsSetting();
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');

  if (quality === undefined) return <p className="muted">読み込み中…</p>;

  return (
    <SessionPlayer
      source={{ kind: 'recorded', videoFileId, position, audio }}
      sourceKey={`recorded:${videoFileId}:${position}:${audio}:${quality}`}
      quality={quality}
      captions={captions}
      ref={playerRef}
      onTimeUpdate={(t) => {
        playing.current = t;
      }}
      renderControls={(media, startPosition) => (
        <PlayerControls
          media={media}
          timeline={{
            kind: 'recorded',
            duration: duration.data ?? 0,
            offset: startPosition,
            onSeek: setPosition,
          }}
          fullscreenTarget={playerRef}
          captions={{ value: captions, onChange: setCaptions }}
          audio={{
            value: audio,
            onChange: (next) => {
              // 音声や画質を変えたら、今の位置から変換し直す
              setPosition(playing.current);
              setAudio(next);
            },
          }}
          quality={{
            names: qualities.names,
            value: quality,
            onChange: (next) => {
              setPosition(playing.current);
              setSelected(next);
            },
          }}
        />
      )}
    />
  );
};
