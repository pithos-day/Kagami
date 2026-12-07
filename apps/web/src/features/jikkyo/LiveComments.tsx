import { useRef } from 'react';
import type { Media } from '../player/HlsVideo.tsx';
import { wallTimeAt } from '../player/timeline.ts';
import { useFragments } from '../player/useFragments.ts';
import { CommentLayer } from './CommentLayer.tsx';
import type { JikkyoComment } from './socket.ts';

/**
 * ライブの実況コメントを、映像の放送時刻に合わせて流す。
 * コメントの受信はページで行い（useLiveCommentFeed）、受信した配列を comments で受け取る。
 * 録画から再生しているときは、映像の放送時刻を wallTime で渡す
 */
export const LiveComments = ({
  media,
  comments,
  wallTime: videoWallTime,
}: {
  media: Media;
  comments: JikkyoComment[];
  wallTime?: () => number;
}) => {
  const { video, hls } = media;
  const fragments = useFragments(hls);
  const fragmentsRef = useRef(fragments);
  fragmentsRef.current = fragments;

  // 放送時刻。hls.js がなければ（Safari のネイティブ再生）最新からの遅れで見積もる
  const wallTime = () => {
    if (videoWallTime) return videoWallTime();
    const at = wallTimeAt(fragmentsRef.current, video.currentTime);
    if (at !== undefined) return at;
    const seekable = video.seekable;
    if (seekable.length === 0) return undefined;
    return Date.now() - (seekable.end(seekable.length - 1) - video.currentTime) * 1000;
  };

  return <CommentLayer video={video} comments={comments} wallTime={wallTime} />;
};
