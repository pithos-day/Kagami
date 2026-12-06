import { useEffect, useRef, useState } from 'react';
import { MINUTE_MS } from '../../lib/time.ts';
import type { Media } from '../player/HlsVideo.tsx';
import { TIMESHIFT_SPAN_MS, wallTimeAt } from '../player/timeline.ts';
import { useFragments } from '../player/useFragments.ts';
import { CommentLayer } from './CommentLayer.tsx';
import { usePastComments } from './pastComments.ts';
import { commentAdder, connectJikkyo, type JikkyoComment } from './socket.ts';

/**
 * ライブの実況コメント。NX-Jikkyo から受信しながら、映像の放送時刻に合わせて流す。
 * 見始める前のコメントも巻き戻せる範囲（TIMESHIFT_SPAN_MS）の分を取って、巻き戻したところで流す。
 * 録画から再生しているときは、映像の放送時刻を wallTime で渡す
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
  const [add] = useState(() => commentAdder(comments));
  // 巻き戻すたびに作り直されるので、取る範囲の始まりは 10 分単位にそろえてキャッシュを効かせる
  const [from] = useState(() => {
    const step = 10 * MINUTE_MS;
    return Math.ceil((Date.now() - TIMESHIFT_SPAN_MS) / step) * step;
  });
  const past = usePastComments(jikkyoId, from);

  useEffect(() => connectJikkyo(jikkyoId, add), [jikkyoId, add]);
  useEffect(() => {
    for (const comment of past.data ?? []) add(comment);
  }, [past.data, add]);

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
