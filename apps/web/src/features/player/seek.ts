/** 操作部のシーク。ライブは放送時刻で、録画は録画の先頭からの秒で動く */

import { clamp } from '../../lib/clamp.ts';
import type { Media } from './HlsVideo.tsx';
import { liveSeekLimit } from './liveStart.ts';
import type { Timeline } from './PlayerControls.tsx';
import {
  chaseWallTime,
  isPlayingRecording,
  type LiveSeek,
  resolveLiveSeek,
  type Timed,
  TRANSCODED_END_MARGIN_SEC,
  wallTimeAt,
} from './timeline.ts';

type LiveTimeline = Extract<Timeline, { kind: 'live' }>;
/** 長さの決まっているもの（録画と、mp4 などのファイル） */
type FixedTimeline = Exclude<Timeline, { kind: 'live' }>;

/** 録画の先頭からの再生位置（秒）。ファイルとライブは video の秒 */
export const positionOf = (video: HTMLVideoElement, timeline: Timeline) =>
  (timeline.kind === 'recorded' ? timeline.offset : 0) + video.currentTime;

/** 録画やファイルの長さ（秒） */
export const durationOf = (video: HTMLVideoElement, timeline: FixedTimeline) =>
  timeline.kind === 'recorded' ? timeline.duration : video.duration;

/** 録画やファイルの、先頭から position 秒へ動く */
export const seekFixed = (video: HTMLVideoElement, timeline: FixedTimeline, position: number) => {
  if (timeline.kind === 'recorded') seekRecorded(video, timeline, position);
  else video.currentTime = position;
};

/**
 * CM の区間と同じ単位での再生位置。ライブは放送時刻（ミリ秒）、録画とファイルは先頭からの秒。
 * 1 秒がこの単位でいくつかは cmUnitsPerSecond
 */
export const cmPositionOf = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: Timeline,
) =>
  timeline.kind === 'live' ? liveWallTime(video, fragments, timeline) : positionOf(video, timeline);

/** CM の区間の単位での 1 秒（ライブは放送時刻のミリ秒、録画とファイルは秒） */
export const cmUnitsPerSecond = (timeline: Timeline) => (timeline.kind === 'live' ? 1000 : 1);

/** CM の区間と同じ単位の位置 to へ動く */
export const seekToCmPosition = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: Timeline,
  to: number,
) => {
  if (timeline.kind === 'live') seekLive(video, fragments, timeline, to);
  else seekFixed(video, timeline, to);
};

/** ライブ視聴の再生位置の放送時刻。録画から再生しているときは録画の位置から求める */
export const liveWallTime = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: LiveTimeline,
) => {
  const recording = timeline.recording;
  if (isPlayingRecording(recording)) {
    return chaseWallTime({ from: recording.from, offset: recording.offset }, video.currentTime);
  }
  return wallTimeAt(fragments, video.currentTime);
};

/** ライブ視聴で放送時刻 wall へ動く。受信していない区間は録画から再生する */
export const seekLive = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: LiveTimeline,
  wall: number,
) => {
  const target = resolveLiveSeek({
    wall: Math.min(wall, Date.now()),
    now: Date.now(),
    fragments,
    seekableEnd: liveSeekableEnd(video, timeline),
    recording: timeline.recording,
  });
  if (target) applyLiveSeek(video, timeline, target);
};

export const applyLiveSeek = (
  video: HTMLVideoElement,
  timeline: LiveTimeline,
  target: LiveSeek,
) => {
  if (target.kind === 'media') video.currentTime = Math.max(seekableStart(video), target.time);
  else if (target.kind === 'recording') timeline.recording?.onSeek(target.position);
  else timeline.recording?.onLive();
};

export const seekableStart = (video: HTMLVideoElement) =>
  video.seekable.length > 0 ? video.seekable.start(0) : 0;
export const seekableEnd = (video: HTMLVideoElement) =>
  video.seekable.length > 0 ? video.seekable.end(video.seekable.length - 1) : video.duration || 0;

/** ライブで動いてよいいちばん先（video の秒）。最新から LIVE_DELAY_SEC 手前まで */
export const liveSeekLimitOf = (video: HTMLVideoElement) =>
  liveSeekLimit(seekableStart(video), seekableEnd(video));

/** ライブ視聴のシークの行き先の上限。録画から再生しているときは録画の変換済みの範囲、ライブは liveSeekLimitOf */
export const liveSeekableEnd = (video: HTMLVideoElement, timeline: LiveTimeline) =>
  isPlayingRecording(timeline.recording) ? seekableEnd(video) : liveSeekLimitOf(video);

/**
 * ライブの最新の位置（video の秒）。hls.js があればその追いかける位置、なければシークできるいちばん先。
 * どちらも最新から LIVE_DELAY_SEC より近づけない
 */
export const liveEdge = (video: HTMLVideoElement, hls: Media['hls']) =>
  Math.min(hls?.liveSyncPosition ?? Number.POSITIVE_INFINITY, liveSeekLimitOf(video));

/** 録画のシーク。変換済みの範囲なら video の中で動き、それより先は変換し直す */
export const seekRecorded = (
  video: HTMLVideoElement,
  timeline: Extract<Timeline, { kind: 'recorded' }>,
  position: number,
) => {
  const target = clamp(position, 0, timeline.duration);
  const local = target - timeline.offset;
  if (local >= 0 && local <= seekableEnd(video) - TRANSCODED_END_MARGIN_SEC)
    video.currentTime = local;
  else timeline.onSeek(target);
};
