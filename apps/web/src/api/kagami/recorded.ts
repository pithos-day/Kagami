import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from './request.ts';

/** 録画ごとの記録。キーはどれも録画 ID */
export type RecordedMeta = {
  /** 予約した人のユーザー ID（削除されたユーザーは空文字）。Kagami の外で予約した録画は入らない */
  owners: Record<string, string>;
  /** お気に入りにした人の数 */
  favorites: Record<string, number>;
  /** 自分がお気に入りにした録画 */
  myFavorites: string[];
  /** 保存した実況コメントの数。0 件の録画とまだ保存していない録画は入らない */
  comments: Record<string, number>;
  /** 自分がどこまで見たか（録画の先頭からの秒） */
  progress: Record<string, number>;
  /** 保存用の mp4 にエンコードした記録 */
  archives: Record<string, RecordedArchive>;
  /** エンコードが終わってから元の TS を消すまでの時間（ミリ秒） */
  archiveTsRetentionMs?: number;
  /** これより前に終わった録画は、自動ではエンコードしない（ミリ秒）。エンコードを切っていれば入らない */
  archiveSince?: number;
};

/** 保存用の mp4 へのエンコードの記録（server の store.Archive） */
export type RecordedArchive = {
  state: 'encoding' | 'done' | 'failed';
  tsVideoFileId: number;
  /** EPGStation に登録した mp4 のビデオファイル ID */
  encodedVideoFileId?: number;
  attempts: number;
  error?: string;
  permanent?: boolean;
  /** 字幕のデータと副音声を別に残したか */
  captions?: boolean;
  subAudio?: boolean;
  doneAt?: number;
  tsDeletedAt?: number;
  /** TS と mp4 の先頭の放送時刻（ミリ秒）。分からなければ入らない（番組の時刻と長さから見積もる） */
  tsStartAt?: number;
  encodedStartAt?: number;
  /** mp4 の中で、受信の途切れを黒で埋めた区間（mp4 の先頭からの秒） */
  gaps?: [number, number][];
};

const metaKey = ['recordedMeta'] as const;

/**
 * 録画ごとの記録。poll を渡すと、それが true のあいだ取り直し続ける（エンコードの進み具合を待つときなど）
 */
export const useRecordedMeta = (poll?: (meta: RecordedMeta) => boolean) =>
  useQuery({
    queryKey: metaKey,
    queryFn: () => request<RecordedMeta>('/api/kagami/recorded-meta'),
    refetchInterval: (query) =>
      poll && query.state.data && poll(query.state.data) ? META_POLL_MS : false,
  });

const META_POLL_MS = 15 * 1000;

/** エンコードをあきらめた録画を、もう一度エンコードするよう頼む（管理者だけ） */
export const useRetryArchive = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (recordedId: number) =>
      request<void>(`/api/kagami/recorded/${recordedId}/archive/retry`, { method: 'POST' }),
    onSettled: () => client.invalidateQueries({ queryKey: metaKey }),
  });
};

/** お気に入りにする・外す。押してすぐ表示に反映する */
export const useSetFavorite = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ recordedId, on }: { recordedId: number; on: boolean }) =>
      request<void>(`/api/kagami/recorded/${recordedId}/favorite`, {
        method: on ? 'PUT' : 'DELETE',
      }),
    onMutate: async ({ recordedId, on }) => {
      await client.cancelQueries({ queryKey: metaKey });
      const previous = client.getQueryData<RecordedMeta>(metaKey);
      if (previous) client.setQueryData(metaKey, toggleFavorite(previous, String(recordedId), on));
      return { previous };
    },
    onError: (_error, _vars, context) => {
      if (context?.previous) client.setQueryData(metaKey, context.previous);
    },
    onSettled: () => client.invalidateQueries({ queryKey: metaKey }),
  });
};

export const toggleFavorite = (meta: RecordedMeta, id: string, on: boolean): RecordedMeta => {
  const mine = meta.myFavorites.includes(id);
  if (mine === on) return meta;
  const count = (meta.favorites[id] ?? 0) + (on ? 1 : -1);
  const favorites = { ...meta.favorites, [id]: count };
  if (count <= 0) delete favorites[id];
  return {
    ...meta,
    favorites,
    myFavorites: on ? [...meta.myFavorites, id] : meta.myFavorites.filter((x) => x !== id),
  };
};

/**
 * どこまで見たかを記録する。ページを閉じるときにも送れるように keepalive で送る。
 * 失敗しても再生は続けるので、エラーは捨てる
 */
export const saveProgress = (recordedId: number, position: number) => {
  void fetch(`/api/kagami/recorded/${recordedId}/progress`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ position }),
    keepalive: true,
  }).catch(() => {});
};

/** 関連する録画（録画の詳細ページの右側に出す）。server が同じルール・似た番組名・新しい順で選ぶ */
export type RelatedRecorded = {
  id: number;
  channelId: number;
  startAt: number;
  endAt: number;
  name: string;
  isRecording: boolean;
  isEncoding: boolean;
  isProtected: boolean;
  thumbnails?: number[];
  videoFiles?: { id: number; type: 'ts' | 'encoded' }[];
};

export const useRelatedRecorded = (recordedId: number) =>
  useQuery({
    queryKey: ['recorded', recordedId, 'related'],
    queryFn: () =>
      request<{ records: RelatedRecorded[] }>(`/api/kagami/recorded/${recordedId}/related`),
    select: (data) => data.records,
    staleTime: 60 * 1000,
  });
