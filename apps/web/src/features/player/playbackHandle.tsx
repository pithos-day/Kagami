import { type RefObject, useEffect } from 'react';
import type { Media } from './HlsVideo.tsx';
import type { Timeline } from './PlayerControls.tsx';
import { liveSeekLimitOf, liveWallTime, seekableEnd, seekableStart, seekLive } from './seek.ts';
import { isPlayingRecording, liveAvailableRanges, type Range } from './timeline.ts';
import { useFragments } from './useFragments.ts';

/**
 * プレイヤーの外（コメントリストなど）から、再生位置を読んだり動かしたりするためのもの。
 * 時刻はどれも放送時刻（Unix ミリ秒）
 */
export type PlaybackHandle = {
  /** いま映っている場面の放送時刻。分からなければ undefined */
  wallTime: () => number | undefined;
  /** 放送時刻 wall へ動く */
  seek: (wall: number) => void;
  /** 巻き戻せる区間（ライブだけ。録画は全体を見られるので undefined） */
  ranges?: () => Range[];
};

/** ライブのプレイヤーの再生位置を handle に入れる（操作部と同じ timeline を渡す） */
export const LivePlaybackHandle = ({
  media,
  timeline,
  handle,
}: {
  media: Media;
  timeline: Extract<Timeline, { kind: 'live' }>;
  handle: RefObject<PlaybackHandle | undefined>;
}) => {
  const fragments = useFragments(media.hls);
  const { video } = media;
  // hls.js がなければ（Safari のネイティブ再生）放送時刻が分からないので、最新からの遅れで見積もる
  const native = !media.hls && !isPlayingRecording(timeline.recording);
  useEffect(() => {
    handle.current = {
      wallTime: () =>
        native
          ? Date.now() - (seekableEnd(video) - video.currentTime) * 1000
          : liveWallTime(video, fragments, timeline),
      seek: (wall) => {
        if (native) {
          const time = seekableEnd(video) - (Date.now() - wall) / 1000;
          video.currentTime = Math.max(
            seekableStart(video),
            Math.min(time, liveSeekLimitOf(video)),
          );
        } else seekLive(video, fragments, timeline, wall);
      },
      ranges: () => {
        const now = Date.now();
        if (!native) return liveAvailableRanges(fragments, timeline.recording, now);
        const received = {
          from: now - (seekableEnd(video) - seekableStart(video)) * 1000,
          to: now,
        };
        return timeline.recording
          ? [received, { from: timeline.recording.from, to: now }]
          : [received];
      },
    };
  });
  useEffect(
    () => () => {
      handle.current = undefined;
    },
    [handle],
  );
  return null;
};

/** 再生位置の読み方と動かし方を handle に入れる（録画のプレイヤーなど、呼ぶ側で作るとき） */
export const SetPlaybackHandle = ({
  handle,
  value,
}: {
  handle: RefObject<PlaybackHandle | undefined>;
  value: PlaybackHandle;
}) => {
  useEffect(() => {
    handle.current = value;
  });
  useEffect(
    () => () => {
      handle.current = undefined;
    },
    [handle],
  );
  return null;
};
