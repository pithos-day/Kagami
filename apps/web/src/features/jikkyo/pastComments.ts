import { useQuery } from '@tanstack/react-query';
import { request } from '../../api/kagami/request.ts';
import { MINUTE_MS } from '../../lib/time.ts';
import { parseCommand } from './command.ts';
import type { JikkyoComment } from './socket.ts';

type Response = {
  comments: {
    thread: number;
    no: number;
    at: number;
    mail?: string;
    text: string;
    userId?: string;
    premium?: boolean;
  }[];
};

/** server の応答を、WebSocket で受け取ったものと同じ形にする（キーも同じにして重ならないようにする） */
const toJikkyoComments = (data: Response): JikkyoComment[] =>
  data.comments.map((c) => ({
    key: `${c.thread}:${c.no}`,
    at: c.at,
    text: c.text,
    style: parseCommand(c.mail),
    no: c.no,
    userId: c.userId,
    premium: c.premium === true,
  }));

/**
 * 見始める前に投稿された実況コメント（from からいままで）。巻き戻したところでも流せるようにする。
 * 新しいものは WebSocket で受け取るので、取るのは開いたときの 1 度だけ
 */
export const usePastComments = (jikkyoId: string, from: number, enabled = true) =>
  useQuery({
    enabled,
    queryKey: ['jikkyoPastComments', jikkyoId, from],
    staleTime: 5 * MINUTE_MS,
    queryFn: () =>
      request<Response>(
        `/api/kagami/jikkyo/${encodeURIComponent(jikkyoId)}/comments?from=${from}&to=${Date.now()}`,
      ),
    select: toJikkyoComments,
  });
