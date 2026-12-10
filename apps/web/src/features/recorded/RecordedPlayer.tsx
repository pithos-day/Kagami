import { type RefObject, useCallback, useMemo, useRef, useState } from 'react';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import type { Clip } from '../../api/kagami/clips.ts';
import type { HistoryTarget } from '../../api/kagami/history.ts';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { t } from '../../i18n/index.ts';
import { clipWindow, windowTooShort } from '../../lib/clipRange.ts';
import type { Span } from '../../lib/cmDetect.ts';
import { ClipCreatedNotice, leaveFullscreen, MuteWhile, useClipParam } from '../clips/clipHost.tsx';
import { RecordedClipEditor } from '../clips/clipSources.tsx';
import { CommentLayer } from '../jikkyo/CommentLayer.tsx';
import { useCommentAppearance } from '../jikkyo/commentStyle.ts';
import { commentsControl } from '../jikkyo/commentsControl.ts';
import { commentHeatmap } from '../jikkyo/heatmap.ts';
import { useRecordedComments } from '../jikkyo/recordedComments.ts';
import { useCommentsSetting } from '../jikkyo/useCommentsSetting.ts';
import { useQualities } from '../player/backend.ts';
import { PlayerControls, type ProgramSpan } from '../player/PlayerControls.tsx';
import { type PlaybackHandle, SetPlaybackHandle } from '../player/playbackHandle.tsx';
import { unrecordedSetting } from '../player/playerPrefs.ts';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import type { SpeedSetting } from '../player/SettingsMenu.tsx';
import { seekRecorded } from '../player/seek.ts';
import type { AudioTrack } from '../player/session.ts';
import { type Range, recordedBarSpan } from '../player/timeline.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import type { MediaInfo } from '../player/useMediaSession.ts';
import { VideoFilePlayer } from '../player/VideoFilePlayer.tsx';
import { fileStartAt } from './recordingStart.ts';
import { resumePosition, useWatchProgress } from './watchProgress.ts';

type VideoFile = { id: number; type: 'ts' | 'encoded' };
type Recorded = {
  id: number;
  startAt: number;
  endAt: number;
  isRecording?: boolean;
  name: string;
  channelId?: number;
  thumbnails?: number[];
};

/** クリップのエディタを開くボタン。position は押したときの再生位置（録画の先頭からの秒） */
type ClipControl = {
  /** エディタを開いている（プレイヤーの音を消す） */
  active: boolean;
  /** 始められないときはその理由を返す */
  onStart: (position: number) => string | undefined;
};

/** 再生速度・放送時刻の時計・OS のメディアの操作・視聴履歴に渡すもの（TS でも mp4 でも同じ） */
type Extras = {
  speed: SpeedSetting;
  broadcastStart: number;
  info: MediaInfo;
  history: HistoryTarget;
};

/**
 * 録画の実況コメントの表示と、操作部のボタン。
 * startOf はファイルの先頭の放送時刻（記録がなければ録画の長さから見積もるので、数秒ずれることがある）
 */
const useComments = (
  recorded: { id: number; startAt: number; endAt: number },
  durationSec: number | undefined,
  startOf: (durationSec?: number) => number,
) => {
  const saved = useRecordedComments(recorded.id);
  const [enabled, setEnabled] = useCommentsSetting();
  const { heatmap: showHeatmap } = useCommentAppearance();
  const unrecorded = unrecordedSetting.use();
  const controls = commentsControl(enabled, setEnabled, saved);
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
        wallTime={() => startOf(duration()) + position() * 1000}
      />
    ) : null;
  /** 再生バーの上に出す勢いのグラフ。外観設定で消せる */
  // 再生バーと同じく、録っていない部分まで含めた範囲で数える
  const savedComments = saved.available ? saved.comments : undefined;
  const { startAt, endAt } = recorded;
  const heatmap = useMemo(() => {
    if (!showHeatmap || !savedComments || !durationSec) return undefined;
    const fileStart = startOf(durationSec);
    const span = recordedBarSpan(
      durationSec,
      programSpan({ startAt, endAt }, fileStart),
      unrecorded,
    );
    return commentHeatmap(savedComments, fileStart + span.from * 1000, span.to - span.from);
  }, [showHeatmap, unrecorded, savedComments, durationSec, startOf, startAt, endAt]);
  return { controls, layer, heatmap };
};

/** ファイルの中の番組の位置。fileStart はファイルの先頭の放送時刻 */
const programSpan = (
  recorded: { startAt: number; endAt: number },
  fileStart: number,
): ProgramSpan => ({
  start: (recorded.startAt - fileStart) / 1000,
  duration: (recorded.endAt - recorded.startAt) / 1000,
});

/**
 * エンコード済みの mp4 はそのまま再生し、TS は HLS に変換して再生する。
 * 前回どこまで見たかを覚えていて、続きから再生する
 */
export const RecordedPlayer = ({
  file,
  recorded,
  channelName,
  playback,
  cm,
  onPosition,
}: {
  file: VideoFile;
  recorded: Recorded;
  channelName?: string;
  /** 再生位置（ファイルの先頭からの秒）が進んだとき。TV で続きから流すのに使う */
  onPosition?: (position: number) => void;
  /** コメントリストから再生位置を読んだり動かしたりするためのもの */
  playback?: RefObject<PlaybackHandle | undefined>;
  /** 再生バーに出す CM の区間（ファイルの先頭からの秒。試験的な機能） */
  cm?: readonly Span[];
}) => {
  const meta = useRecordedMeta();
  const duration = useVideoDuration(file.id);
  const archive = meta.data?.archives[recorded.id];
  /** 再生するファイルの先頭の放送時刻。録画中は長さが伸びるので、長さから求め直せるようにする */
  const { startAt, endAt } = recorded;
  // 録画中は、長さを測ったときが録画の終わり。長さは伸びていくので、測ったときの長さで見積もる
  const recordingAt = recorded.isRecording ? duration.dataUpdatedAt : undefined;
  const measured = duration.data;
  const startOf = useCallback(
    (durationSec?: number) =>
      recordingAt !== undefined
        ? fileStartAt({ startAt, endAt }, file.id, archive, measured, recordingAt)
        : fileStartAt({ startAt, endAt }, file.id, archive, durationSec),
    [startAt, endAt, file.id, archive, recordingAt, measured],
  );
  /** ファイルの先頭の放送時刻 */
  const fileStart = startOf(duration.data);
  const comments = useComments(recorded, duration.data, startOf);
  const saveProgress = useWatchProgress(recorded.id);
  const report = (position: number) => {
    saveProgress(position);
    onPosition?.(position);
  };
  // 再生速度は画質や音声を変えて操作部を作り直しても保つ
  const [rate, setRate] = useState(1);
  const qualities = useQualities();
  // クリップのエディタ（押した位置。ファイルの先頭からのミリ秒）
  const clipParam = useClipParam();
  const [createdClip, setCreatedClip] = useState<Clip>();
  const fileDuration = duration.data;
  // エディタはファイルの長さが分かってから出す。音を消すのも同じときだけ
  const editorOpen = clipParam.anchor !== undefined && fileDuration !== undefined;
  const clip: ClipControl = {
    active: editorOpen,
    onStart: (position) => {
      // 先頭から 5 秒たっていないと、どこを選んでも作れない
      if (windowTooShort(clipWindow(position * 1000, 0))) return t('clip.unavailable.tooEarly');
      leaveFullscreen();
      setCreatedClip(undefined);
      clipParam.open(position * 1000);
      return undefined;
    },
  };
  const thumbnail = recorded.thumbnails?.[0];
  const extras: Extras = {
    speed: { value: rate, onChange: setRate },
    broadcastStart: fileStart,
    info: {
      title: recorded.name,
      artist: channelName,
      artwork: thumbnail === undefined ? undefined : thumbnailUrl(thumbnail),
    },
    history: {
      kind: 'recorded',
      recordedId: recorded.id,
      channelId: recorded.channelId ?? 0,
      name: recorded.name,
      startAt: recorded.startAt,
      endAt: recorded.endAt,
    },
  };
  if ((meta.isPending && !meta.error) || duration.isPending) {
    return <div className="player player-placeholder muted">{t('common.loading')}</div>;
  }
  const start = resumePosition(meta.data?.progress[recorded.id], duration.data);
  // Kagami がエンコードした mp4 なら、別に残した字幕と副音声も使う
  const archived = archive?.state === 'done' && archive.encodedVideoFileId === file.id;
  const player =
    file.type === 'encoded' ? (
      <EncodedPlayer
        clip={clip}
        fileId={file.id}
        start={start}
        extras={extras}
        comments={comments}
        onTimeUpdate={report}
        program={programSpan(recorded, fileStart)}
        playback={playback}
        fileStart={fileStart}
        cm={cm}
        captionsUrl={
          archived && archive.captions ? `/api/kagami/recorded/${recorded.id}/captions` : undefined
        }
        subAudioUrl={
          archived && archive.subAudio ? `/api/kagami/recorded/${recorded.id}/sub-audio` : undefined
        }
        gaps={archived ? archive.gaps?.map(([from, to]) => ({ from, to })) : undefined}
      />
    ) : (
      <TsPlayer
        clip={clip}
        videoFileId={file.id}
        start={start}
        extras={extras}
        duration={duration.data}
        comments={comments}
        onTimeUpdate={report}
        program={programSpan(recorded, fileStart)}
        playback={playback}
        fileStart={fileStart}
        cm={cm}
      />
    );
  return (
    <>
      {player}
      {createdClip && (
        <div className="mt-3">
          <ClipCreatedNotice clip={createdClip} onClose={() => setCreatedClip(undefined)} />
        </div>
      )}
      {editorOpen && clipParam.anchor !== undefined && fileDuration !== undefined && (
        <RecordedClipEditor
          key={clipParam.anchor}
          recordedId={recorded.id}
          videoFileId={file.id}
          isTs={file.type === 'ts'}
          duration={fileDuration}
          fileStart={fileStart}
          quality={qualities.defaultName}
          programName={recorded.name}
          anchor={Math.min(clipParam.anchor, fileDuration * 1000)}
          onClose={clipParam.close}
          onCreated={(created) => {
            clipParam.close();
            setCreatedClip(created);
          }}
        />
      )}
    </>
  );
};

const EncodedPlayer = ({
  clip,
  fileId,
  start,
  comments,
  onTimeUpdate,
  captionsUrl,
  subAudioUrl,
  program,
  extras,
  playback,
  fileStart,
  cm,
  gaps,
}: {
  clip: ClipControl;
  cm?: readonly Span[];
  fileId: number;
  program: ProgramSpan;
  extras: Extras;
  start: number;
  comments: ReturnType<typeof useComments>;
  onTimeUpdate: (position: number) => void;
  captionsUrl?: string;
  subAudioUrl?: string;
  playback?: RefObject<PlaybackHandle | undefined>;
  fileStart: number;
  /** 受信の途切れを黒で埋めた区間（秒） */
  gaps?: readonly Range[];
}) => {
  const positionRef = useRef(start);
  return (
    <VideoFilePlayer
      src={`/api/epg/videos/${fileId}`}
      videoFileId={fileId}
      captionsUrl={captionsUrl}
      subAudioUrl={subAudioUrl}
      program={program}
      gaps={gaps}
      start={start}
      {...extras}
      onTimeUpdate={(position) => {
        positionRef.current = position;
        onTimeUpdate(position);
      }}
      heatmap={comments.heatmap}
      cm={cm}
      comments={comments.controls}
      clip={{ onStart: () => clip.onStart(positionRef.current) }}
      overlay={(media) => (
        <>
          <MuteWhile media={media} active={clip.active} />
          {comments.layer(
            media.video,
            () => media.video.currentTime,
            () => media.video.duration,
          )}
          {playback && (
            <SetPlaybackHandle
              handle={playback}
              value={{
                wallTime: () => fileStart + media.video.currentTime * 1000,
                seek: (wall) => {
                  media.video.currentTime = Math.max(0, (wall - fileStart) / 1000);
                },
              }}
            />
          )}
        </>
      )}
    />
  );
};

/**
 * TS の HLS 変換は開始位置を指定して始めるので、変換済みの範囲より先へは video のシークで飛べない。
 * 再生バーで変換済みより先を選んだら、その位置から変換し直す。開始位置はバイト位置からの概算なので数秒ずれることがあり、
 * 表示する時刻は transcoder が返す実際の開始位置から数える。
 */
const TsPlayer = ({
  clip,
  videoFileId,
  start,
  duration,
  comments,
  onTimeUpdate,
  program,
  extras,
  playback,
  fileStart,
  cm,
}: {
  clip: ClipControl;
  cm?: readonly Span[];
  videoFileId: number;
  program: ProgramSpan;
  extras: Extras;
  start: number;
  duration: number | undefined;
  comments: ReturnType<typeof useComments>;
  onTimeUpdate: (position: number) => void;
  playback?: RefObject<PlaybackHandle | undefined>;
  fileStart: number;
}) => {
  const qualities = useQualities();
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  /** 変換を始める位置（録画の先頭からの秒）。変えるとその位置から変換し直す */
  const [transcodeFrom, setTranscodeFrom] = useState(start);
  /** いまの再生位置（録画の先頭からの秒） */
  const currentPositionRef = useRef(start);
  const [captions, setCaptions] = useCaptionsSetting();
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');

  if (quality === undefined) return <p className="muted">{t('common.loading')}</p>;

  return (
    <SessionPlayer
      source={{ kind: 'recorded', videoFileId, position: transcodeFrom, audio }}
      sourceKey={`recorded:${videoFileId}:${transcodeFrom}:${audio}:${quality}`}
      quality={quality}
      captions={captions}
      ref={playerRef}
      onTimeUpdate={(t) => {
        currentPositionRef.current = t;
        onTimeUpdate(t);
      }}
      renderControls={(media, startPosition) => {
        const timeline = {
          kind: 'recorded' as const,
          duration: duration ?? 0,
          offset: startPosition,
          onSeek: setTranscodeFrom,
          program,
          videoFileId,
        };
        return (
          <>
            <MuteWhile media={media} active={clip.active} />
            {/* 変換は startPosition 秒から始まっている */}
            {comments.layer(
              media.video,
              () => startPosition + media.video.currentTime,
              () => duration,
            )}
            {playback && (
              <SetPlaybackHandle
                handle={playback}
                value={{
                  wallTime: () => fileStart + (startPosition + media.video.currentTime) * 1000,
                  seek: (wall) => seekRecorded(media.video, timeline, (wall - fileStart) / 1000),
                }}
              />
            )}
            <PlayerControls
              media={media}
              timeline={timeline}
              fullscreenTarget={playerRef}
              {...extras}
              captions={{ value: captions, onChange: setCaptions }}
              comments={comments.controls}
              heatmap={comments.heatmap}
              cm={cm}
              clip={{ onStart: () => clip.onStart(currentPositionRef.current) }}
              audio={{
                value: audio,
                onChange: (next) => {
                  // 音声や画質を変えたら、今の位置から変換し直す
                  setTranscodeFrom(currentPositionRef.current);
                  setAudio(next);
                },
              }}
              quality={{
                names: qualities.names,
                value: quality,
                onChange: (next) => {
                  setTranscodeFrom(currentPositionRef.current);
                  setSelected(next);
                },
              }}
            />
          </>
        );
      }}
    />
  );
};
