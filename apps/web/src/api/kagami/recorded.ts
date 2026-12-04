import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from './auth.ts';

/** 録画ごとの記録。キーはどれも録画 ID */
export type RecordedMeta = {
  /** 予約した人のユーザー ID（削除されたユーザーは空文字）。Kagami の外で予約した録画は入らない */
  owners: Record<string, string>;
  /** お気に入りにした人の数 */
  favorites: Record<string, number>;
  /** 自分がお気に入りにした録画 */
  myFavorites: string[];
  /** 自分がどこまで見たか（録画の先頭からの秒） */
  progress: Record<string, number>;
};

const metaKey = ['recordedMeta'] as const;

export const useRecordedMeta = () =>
  useQuery({
    queryKey: metaKey,
    queryFn: () => request<RecordedMeta>('/api/kagami/recorded-meta'),
  });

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
