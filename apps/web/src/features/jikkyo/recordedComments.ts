import { useQuery } from '@tanstack/react-query';
import { request } from '../../api/kagami/request.ts';
import { t } from '../../i18n/index.ts';
import { MINUTE_MS } from '../../lib/time.ts';
import { parseCommand } from './command.ts';
import type { JikkyoComment } from './socket.ts';

type Response =
  | {
      status: 'saved';
      jikkyoName: string;
      // no・userId・premium は、これらを保存する前に保存した録画にはない
      comments: {
        at: number;
        mail?: string;
        text: string;
        no?: number;
        userId?: string;
        premium?: boolean;
      }[];
    }
  | { status: 'pending'; jikkyoName: string }
  | { status: 'none' };

export type RecordedComments =
  | { available: true; comments: JikkyoComment[]; label: string }
  | { available: false; reason: string };

/** API の応答を、再生で使う形にする */
const toRecordedComments = (data: Response): RecordedComments => toSavedComments(data, 'recorded');
const toClipComments = (data: Response): RecordedComments => toSavedComments(data, 'clip');

const toSavedComments = (data: Response, kind: 'recorded' | 'clip'): RecordedComments => {
  switch (data.status) {
    case 'saved':
      return {
        available: true,
        label: t('comments.source', { name: data.jikkyoName }),
        comments: data.comments.map((c, i) => ({
          key: String(i),
          at: c.at,
          text: c.text,
          style: parseCommand(c.mail),
          no: c.no,
          userId: c.userId,
          premium: c.premium === true,
        })),
      };
    case 'pending':
      return { available: false, reason: t('comments.recorded.pending') };
    default:
      return {
        available: false,
        reason: t(kind === 'clip' ? 'comments.clip.none' : 'comments.recorded.none'),
      };
  }
};

/** 録画に保存した実況コメント（録画中に NX-Jikkyo の番組と一致したものだけ、録画が終わると保存される） */
export const useRecordedComments = (recordedId: number): RecordedComments => {
  const query = useQuery({
    queryKey: ['recorded', recordedId, 'comments'],
    queryFn: () => request<Response>(`/api/kagami/recorded/${recordedId}/comments`),
    staleTime: MINUTE_MS,
    // 毎回同じ関数を渡し、コメントの配列を作り直さない（作り直すと描画がやり直しになる）
    select: toRecordedComments,
  });
  if (query.isPending) return { available: false, reason: t('comments.checking.recorded') };
  if (query.isError) return { available: false, reason: t('comments.recorded.error') };
  return query.data;
};

/** クリップと一緒に保存した実況コメント（作ったときに、切り出した区間の分だけ保存する） */
export const useClipComments = (clipId: string): RecordedComments => {
  const query = useQuery({
    queryKey: ['clips', clipId, 'comments'],
    queryFn: () => request<Response>(`/api/kagami/clips/${clipId}/comments`),
    staleTime: MINUTE_MS,
    select: toClipComments,
  });
  if (query.isPending) return { available: false, reason: t('comments.checking.recorded') };
  if (query.isError) return { available: false, reason: t('comments.recorded.error') };
  return query.data;
};
