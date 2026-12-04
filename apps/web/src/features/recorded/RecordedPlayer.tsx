import { useRef, useState } from 'react';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { CommentLayer } from '../jikkyo/CommentLayer.tsx';
import { useRecordedComments } from '../jikkyo/recordedComments.ts';
import { useCommentsSetting } from '../jikkyo/useCommentsSetting.ts';
import { useQualities } from '../player/backend.ts';
import { PlayerControls } from '../player/PlayerControls.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import type { AudioTrack } from '../player/session.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import { VideoFilePlayer } from '../player/VideoFilePlayer.tsx';
import { recordingStartAt } from './recordingStart.ts';

type VideoFile = { id: number; type: 'ts' | 'encoded' };
type Recorded = { id: number; startAt: number; endAt: number };

/**
 * 録画の実況コメントの表示と、操作部のボタン。
 * ファイルの先頭の放送時刻は録画の長さから見積もる（数秒ずれることがある）
 */
const useComments = (recorded: Recorded) => {
  const saved = useRecordedComments(recorded.id);
  const [enabled, setEnabled] = useCommentsSetting();
  const controls = {
    value: enabled,
    onChange: setEnabled,
    label: saved.available ? saved.label : undefined,
    disabledReason: saved.available ? undefined : saved.reason,
  };
  /** position: 録画の先頭からの再生位置（秒）、duration: 録画ファイルの長さ（秒） */
  const layer = (
    video: HTMLVideoElement,
    position: () => number,
    duration: () => number | undefined,
  ) =>
    enabled && saved.available ? (
      <CommentLayer
        video={video}
        comments={saved.comments}
        wallTime={() =>
          recordingStartAt(recorded.startAt, recorded.endAt, duration()) + position() * 1000
        }
      />
    ) : null;
  return { controls, layer };
};

/** エンコード済みの mp4 はそのまま再生し、TS は HLS に変換して再生する */
export const RecordedPlayer = ({ file, recorded }: { file: VideoFile; recorded: Recorded }) => {
  const comments = useComments(recorded);
  return file.type === 'encoded' ? (
    <VideoFilePlayer
      src={`/api/epg/videos/${file.id}`}
      comments={comments.controls}
      overlay={({ video }) =>
        comments.layer(
          video,
          () => video.currentTime,
          () => video.duration,
        )
      }
    />
  ) : (
    <TsPlayer videoFileId={file.id} comments={comments} />
  );
};

/**
 * TS の HLS 変換は開始位置を指定して始めるので、変換済みの範囲より先へは video のシークで飛べない。
 * 再生バーで変換済みより先を選んだら、その位置から変換し直す。開始位置はバイト位置からの概算なので数秒ずれることがあり、
 * 表示する時刻は transcoder が返す実際の開始位置から数える。
 */
const TsPlayer = ({
  videoFileId,
  comments,
}: {
  videoFileId: number;
  comments: ReturnType<typeof useComments>;
}) => {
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
        <>
          {/* 変換は startPosition 秒から始まっている */}
          {comments.layer(
            media.video,
            () => startPosition + media.video.currentTime,
            () => duration.data,
          )}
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
            comments={comments.controls}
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
        </>
      )}
    />
  );
};
