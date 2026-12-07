import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/** server が選び方ごとに選んだ場面（試験的な機能） */
export type ThumbnailCandidate = {
  key: string;
  /** 録画ファイルの先頭からの秒数 */
  position?: number;
  /** その場面の放送時刻（ミリ秒） */
  wallTime?: number;
  /** 選んだコマの点数と、採点したコマの数（画質を見る選び方だけ） */
  score?: number;
  scored?: number;
  /** 選べなかった理由。noComments: コメントがない・少ない、noFrames: コマを読めない */
  unavailable?: 'noComments' | 'noFrames';
};

export type ThumbnailCandidates =
  | { state: 'pending' }
  | { state: 'failed'; error: string }
  | { state: 'ready'; source: 'storyboard' | 'preview'; candidates: ThumbnailCandidate[] };

/** 選んでいる途中なら、この間隔で聞き直す */
const PENDING_INTERVAL = 5000;

/**
 * 録画の videoFileId のファイルで選んだサムネイルの候補。server は作り始めたら pending を返すので、できるまで聞き直す。
 * enabled でなければ聞かない（試験的な機能を出していないとき、A の選び方のとき）
 */
export const useThumbnailCandidates = (
  recordedId: number,
  videoFileId: number | undefined,
  enabled: boolean,
) =>
  useQuery({
    queryKey: ['thumbnailCandidates', recordedId, videoFileId],
    queryFn: () =>
      request<ThumbnailCandidates>(
        `/api/kagami/recorded/${recordedId}/thumbnail-candidates?videoFileId=${videoFileId}`,
      ),
    enabled: enabled && videoFileId !== undefined,
    staleTime: 10 * 60 * 1000,
    refetchInterval: (query) => (query.state.data?.state === 'pending' ? PENDING_INTERVAL : false),
  });
