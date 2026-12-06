import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { queryKeys } from '../epgstation/queries.ts';
import { foldersKey, trashKey } from './keys.ts';
import { request } from './request.ts';

/** ゴミ箱に入れた録画（server の trashItem）。入れたときの番組の情報を残している */
export type TrashItem = {
  id: number;
  trashedAt: number;
  /** ゴミ箱に入れたユーザーの ID */
  by?: string;
  name: string;
  channelId: number;
  startAt: number;
  endAt: number;
  size: number;
  thumbnail?: number;
  /** 自動で完全に削除する時刻 */
  purgeAt: number;
};

/** ゴミ箱の録画（管理者だけ）。新しく入れた順 */
export const useTrash = () =>
  useQuery({
    queryKey: trashKey,
    queryFn: () => request<{ items: TrashItem[]; retentionMs: number }>('/api/kagami/trash'),
  });

const useInvalidateTrash = () => {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: trashKey }),
      client.invalidateQueries({ queryKey: queryKeys.recorded }),
      client.invalidateQueries({ queryKey: queryKeys.storages }),
      client.invalidateQueries({ queryKey: ['recordedMeta'] }),
      client.invalidateQueries({ queryKey: foldersKey }),
    ]);
};

/** ゴミ箱から録画一覧に戻す */
export const useRestoreTrash = () => {
  const invalidate = useInvalidateTrash();
  return useMutation({
    mutationFn: (recordedId: number) =>
      request<void>(`/api/kagami/trash/${recordedId}/restore`, { method: 'POST' }),
    onSettled: invalidate,
  });
};

/** ゴミ箱の録画を今すぐ完全に削除する。録画ファイルも消え、元に戻せない */
export const usePurgeTrash = () => {
  const invalidate = useInvalidateTrash();
  return useMutation({
    mutationFn: (recordedId: number) =>
      request<void>(`/api/kagami/trash/${recordedId}`, { method: 'DELETE' }),
    onSettled: invalidate,
  });
};
