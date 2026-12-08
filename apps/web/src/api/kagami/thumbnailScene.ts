import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/**
 * server が選んだ、録画のサムネイルにする場面。
 * - pending: 選んでいる
 * - waitingCm: CM を検出し終えるのを待っている（CM の場面を選ばないように）
 * - ready: videoFileId のファイルの scene.position 秒。コマを読めなければ position がない
 */
export type ThumbnailScene =
  | { state: 'pending' }
  | { state: 'waitingCm' }
  | { state: 'failed'; error: string }
  | {
      state: 'ready';
      source: 'storyboard' | 'preview';
      videoFileId: number;
      scene: { position?: number; wallTime?: number; score?: number; scored?: number };
    };

/** 選んでいる途中なら、この間隔で聞き直す */
const PENDING_INTERVAL = 5000;
/** CM を検出し終えるのを待っているなら、この間隔で聞き直す（録画 1 本の検出に数分かかる） */
const WAITING_CM_INTERVAL = 60_000;

/** 録画のサムネイルにする場面。server は選び始めたら pending を返すので、できるまで聞き直す */
export const useThumbnailScene = (recordedId: number) =>
  useQuery({
    queryKey: ['thumbnailScene', recordedId],
    queryFn: () => request<ThumbnailScene>(`/api/kagami/recorded/${recordedId}/thumbnail-scene`),
    staleTime: 10 * 60 * 1000,
    refetchInterval: (query) => {
      const state = query.state.data?.state;
      if (state === 'pending') return PENDING_INTERVAL;
      if (state === 'waitingCm') return WAITING_CM_INTERVAL;
      return false;
    },
  });
