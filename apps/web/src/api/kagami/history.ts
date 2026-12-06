import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { queryClient } from '../../queryClient.ts';
import { json, request } from './request.ts';

/** 視聴履歴の 1 件（server の store.HistoryEntry）。番組の情報は見たときのものを残す（録画を消しても出せるように） */
export type HistoryEntry = {
  id: string;
  kind: 'live' | 'recorded';
  /** 録画を見たときの録画 ID */
  recordedId?: number;
  channelId: number;
  /** ライブで見た番組の ID */
  programId?: number;
  name: string;
  startAt: number;
  endAt: number;
  /** 最後に見た時刻（Unix ミリ秒） */
  watchedAt: number;
  /** サムネイルを保存した時刻。なければサムネイルはない */
  thumbnail?: number;
};

/** 見始めたときに送る番組の情報 */
export type HistoryTarget = Pick<
  HistoryEntry,
  'kind' | 'recordedId' | 'channelId' | 'programId' | 'name' | 'startAt' | 'endAt'
>;

type HistoryList = {
  entries: HistoryEntry[];
  /** 残す日数。0 なら無制限 */
  retentionDays: number;
};

const historyKey = ['history'] as const;

/** 自分の視聴履歴（新しい順） */
export const useHistory = () =>
  useQuery({
    queryKey: historyKey,
    queryFn: () => request<HistoryList>('/api/kagami/history'),
  });

/** 見たことを記録する。同じ番組・録画をもう一度見たら、見た時刻を新しくする */
export const recordHistory = (target: HistoryTarget) =>
  request<HistoryEntry>('/api/kagami/history', json('POST', target));

/** 履歴のサムネイル（JPEG）を保存する */
export const uploadHistoryThumbnail = (id: string, image: Blob) =>
  request<HistoryEntry>(`/api/kagami/history/${encodeURIComponent(id)}/thumbnail`, {
    method: 'PUT',
    headers: { 'Content-Type': 'image/jpeg' },
    body: image,
  });

export const historyThumbnailUrl = (entry: HistoryEntry) =>
  entry.thumbnail === undefined
    ? undefined
    : `/api/kagami/history/${encodeURIComponent(entry.id)}/thumbnail?v=${entry.thumbnail}`;

/**
 * 1 件を削除する。ページを離れるときにも送れるように keepalive で送る。
 * 消せたら一覧から除いて true を返す。消せなかったら一覧を読み直して false を返す
 */
export const deleteHistory = (id: string) =>
  fetch(`/api/kagami/history/${encodeURIComponent(id)}`, { method: 'DELETE', keepalive: true })
    .then((res) => {
      if (!res.ok && res.status !== 404) throw new Error(`${res.status} ${res.statusText}`);
      queryClient.setQueryData<HistoryList>(
        historyKey,
        (list) => list && { ...list, entries: list.entries.filter((e) => e.id !== id) },
      );
      return true;
    })
    .catch(() => {
      void queryClient.invalidateQueries({ queryKey: historyKey });
      return false;
    });

/** 履歴を見たあとで一覧を読み直す（見ている間に増えた分を出す） */
export const useInvalidateHistory = () => {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: historyKey });
};

type HistorySettings = { retentionDays: number };
const settingsKey = ['historySettings'] as const;

/** 視聴履歴を残す日数（アプリの設定） */
export const useHistorySettings = () =>
  useQuery({
    queryKey: settingsKey,
    queryFn: () => request<HistorySettings>('/api/kagami/history-settings'),
  });

export const useUpdateHistorySettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (settings: HistorySettings) =>
      request<HistorySettings>('/api/kagami/history-settings', json('PUT', settings)),
    onSuccess: (data) => {
      client.setQueryData(settingsKey, data);
      void client.invalidateQueries({ queryKey: historyKey });
    },
  });
};
