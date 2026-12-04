import { useEffect, useRef, useState } from 'react';
import type { Media } from '../player/HlsVideo.tsx';
import { wallTimeAt } from '../player/timeline.ts';
import { useFragments } from '../player/useFragments.ts';
import { CommentLayer } from './CommentLayer.tsx';
import { connectJikkyo, type JikkyoComment } from './socket.ts';

/**
 * ライブの実況コメント。NX-Jikkyo から受信しながら、映像の放送時刻に合わせて流す。
 * 録画から再生しているときは、映像の放送時刻を wallTime で渡す（受信する前のコメントは出ない）
 */
export const LiveComments = ({
  media,
  jikkyoId,
  wallTime: videoWallTime,
}: {
  media: Media;
  jikkyoId: string;
  wallTime?: () => number;
}) => {
  const { video, hls } = media;
  const fragments = useFragments(hls);
  const fragmentsRef = useRef(fragments);
  fragmentsRef.current = fragments;
  // 受信したコメントはこの配列に足していく（描画のループが毎回読む）
  const [comments] = useState<JikkyoComment[]>(() => []);

  useEffect(() => {
    comments.length = 0;
    return connectJikkyo(jikkyoId, comments);
  }, [jikkyoId, comments]);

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
