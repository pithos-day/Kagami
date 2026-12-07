import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import type { Clip } from '../../api/kagami/clips.ts';
import { request } from '../../api/kagami/request.ts';
import {
  clipWindow,
  segmentMediaTime,
  segmentRanges,
  segmentWallTime,
  type WindowSegment,
} from '../../lib/clipRange.ts';
import { HlsVideo } from '../player/HlsVideo.tsx';
import { livePreviewUrl, recordedPreviewUrl } from '../player/preview.ts';
import type { AudioTrack } from '../player/session.ts';
import { usePlaybackSession } from '../player/usePlaybackSession.ts';
import { ClipEditor, type ClipEditorSource } from './ClipEditor.tsx';

type EditorProps = {
  /** ボタンを押した位置（ライブは放送時刻、録画はファイルの先頭からのミリ秒） */
  anchor: number;
  onClose: () => void;
  onCreated: (clip: Clip) => void;
};

/**
 * ライブで見た区間からクリップを作るエディタ。見ていた画質・音声で残した巻き戻し用のセグメントを、
 * 押した位置から前 3 分だけ並べたプレイリスト（transcoder の /api/play/window）で見る。
 * クリップも同じセグメントから切り出すので、エディタで見た場面のとおりにできる
 */
export const LiveClipEditor = ({
  channelId,
  quality,
  audio,
  programName,
  jikkyoId,
  anchor,
  onClose,
  onCreated,
}: EditorProps & {
  channelId: number;
  quality: string;
  audio: AudioTrack;
  programName: string;
  jikkyoId?: string;
}) => {
  const window = clipWindow(anchor);
  const params = new URLSearchParams({
    quality,
    audio,
    from: String(Math.floor(window.from)),
    to: String(Math.ceil(window.to)),
  });
  const segments = useQuery({
    queryKey: ['clipWindow', channelId, params.toString()],
    queryFn: () =>
      request<{ segments: WindowSegment[] }>(`/api/play/window/${channelId}?${params}`),
    select: (data) => data.segments,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const list = segments.data;
  const available = list ? segmentRanges(list) : undefined;
  const source: ClipEditorSource = {
    anchor,
    window,
    available,
    error: segments.error?.message,
    preview: (onVideo) =>
      list && list.length > 0 ? (
        <HlsVideo
          src={`/api/play/window/${channelId}/index.m3u8?${params}`}
          fromStart
          onMedia={(media) => onVideo(media?.video ?? null)}
        />
      ) : (
        <div className="player-video" />
      ),
    toMediaTime: (ms) => (list ? segmentMediaTime(list, ms) : undefined),
    fromMediaTime: (seconds) => (list ? segmentWallTime(list, seconds) : undefined),
    thumbnailUrl: (ms) => livePreviewUrl({ channelId, quality, audio }, available ?? [], ms),
    defaultTitle: programName,
    request: (selection, title) => ({
      title,
      source: 'live',
      channelId,
      quality,
      audio,
      from: Math.round(selection.from),
      to: Math.round(selection.to),
      programName,
      jikkyoId,
    }),
  };
  return <ClipEditor source={source} onClose={onClose} onCreated={onCreated} />;
};

/**
 * 録画からクリップを作るエディタ。mp4 はファイルをそのまま、TS は押した位置の 3 分前から変換して見る。
 * fileStart はファイルの先頭の放送時刻（コメントを合わせるのに使う）
 */
export const RecordedClipEditor = ({
  recordedId,
  videoFileId,
  isTs,
  duration,
  fileStart,
  quality,
  programName,
  anchor,
  onClose,
  onCreated,
}: EditorProps & {
  recordedId: number;
  videoFileId: number;
  isTs: boolean;
  /** 録画ファイルの長さ（秒） */
  duration: number;
  fileStart: number;
  quality: string | undefined;
  programName: string;
}) => {
  const window = clipWindow(anchor, 0);
  // TS の変換を始めた実際の位置（秒）。変換が始まるまで分からない
  const [startPosition, setStartPosition] = useState<number>();
  const offset = isTs ? startPosition : 0;
  const source: ClipEditorSource = {
    anchor,
    window,
    available: [window],
    preview: (onVideo) =>
      isTs ? (
        quality !== undefined && (
          <TsPreview
            videoFileId={videoFileId}
            position={window.from / 1000}
            quality={quality}
            onStart={setStartPosition}
            onVideo={onVideo}
          />
        )
      ) : (
        <video
          ref={onVideo}
          className="player-video"
          src={`/api/epg/videos/${videoFileId}`}
          playsInline
          preload="auto"
        >
          <track kind="captions" />
        </video>
      ),
    toMediaTime: (ms) => (offset === undefined ? undefined : ms / 1000 - offset),
    fromMediaTime: (seconds) => (offset === undefined ? undefined : (offset + seconds) * 1000),
    thumbnailUrl: (ms) => recordedPreviewUrl(videoFileId, ms / 1000, duration),
    defaultTitle: programName,
    request: (selection, title) => ({
      title,
      source: 'recorded',
      recordedId,
      videoFileId,
      start: selection.from / 1000,
      end: selection.to / 1000,
      at: Math.round(fileStart + selection.from),
    }),
  };
  return <ClipEditor source={source} onClose={onClose} onCreated={onCreated} />;
};

/** 録画の TS を position 秒から変換して再生する。変換を始めた実際の位置を onStart に渡す */
const TsPreview = ({
  videoFileId,
  position,
  quality,
  onStart,
  onVideo,
}: {
  videoFileId: number;
  position: number;
  quality: string;
  onStart: (position: number) => void;
  onVideo: (video: HTMLVideoElement | null) => void;
}) => {
  const session = usePlaybackSession(
    { kind: 'recorded', videoFileId, position, audio: 'main' },
    `clip:${videoFileId}:${position}`,
    quality,
  );
  const start = session.status === 'ready' ? session.startPosition : undefined;
  useEffect(() => {
    if (start !== undefined) onStart(start);
  }, [start, onStart]);
  if (session.status === 'error') return <p className="error">{session.error.message}</p>;
  if (session.status !== 'ready') return <div className="player-video" />;
  return (
    <HlsVideo
      src={session.playlistUrl}
      fromStart
      onMedia={(media) => onVideo(media?.video ?? null)}
    />
  );
};
