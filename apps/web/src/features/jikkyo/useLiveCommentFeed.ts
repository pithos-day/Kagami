import { useEffect, useMemo } from 'react';
import { MINUTE_MS } from '../../lib/time.ts';
import { TIMESHIFT_SPAN_MS } from '../player/timeline.ts';
import { usePastComments } from './pastComments.ts';
import { commentAdder, connectJikkyo, type JikkyoComment } from './socket.ts';

export type CommentFeed = {
  /**
   * 時刻順のコメント。受信するたびにこの配列に足す（流すコメントの描画ループとコメントリストが毎回読む）。
   * 足しても再描画はしないので、読む側が定期的に読み直す
   */
  comments: JikkyoComment[];
  /** 見始める前のコメントを読み込んでいるところ */
  loading: boolean;
};

/**
 * ライブの実況コメントを受信し続ける。流すコメントとコメントリストの両方で使うので、
 * コメントを流していないとき（リストだけ出すとき）も受信する。
 * 見始める前のコメントも、巻き戻せる範囲（TIMESHIFT_SPAN_MS）の分を server から取る
 */
export const useLiveCommentFeed = (jikkyoId: string | undefined): CommentFeed | undefined => {
  // 実況チャンネルが替わったら、コメントの入れ物から作り直す
  const feed = useMemo(() => {
    const comments: JikkyoComment[] = [];
    // 取る範囲の始まりは 10 分単位にそろえてキャッシュを効かせる
    const step = 10 * MINUTE_MS;
    const from = Math.ceil((Date.now() - TIMESHIFT_SPAN_MS) / step) * step;
    return { jikkyoId, comments, add: commentAdder(comments), from };
  }, [jikkyoId]);
  const past = usePastComments(jikkyoId ?? '', feed.from, jikkyoId !== undefined);

  useEffect(() => {
    if (feed.jikkyoId === undefined) return;
    return connectJikkyo(feed.jikkyoId, feed.add);
  }, [feed]);
  useEffect(() => {
    for (const comment of past.data ?? []) feed.add(comment);
  }, [past.data, feed]);

  if (jikkyoId === undefined) return undefined;
  return { comments: feed.comments, loading: past.isPending };
};
