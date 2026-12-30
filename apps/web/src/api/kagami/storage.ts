import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { t } from '../../i18n/index.ts';
import { json, request } from './request.ts';

export type StorageAction = 'block' | 'remove' | 'warn';
export type StorageLimit = { bytes: number; action: StorageAction };
type StorageEvent = { at: number; kind: 'skipped' | 'canceled' | 'removed'; name: string };
type StorageStatus = {
  used: number;
  limit: StorageLimit;
  over: boolean;
  events: StorageEvent[];
  /** クリップの数と mp4 の合計（ゴミ箱のものも含む。録画の上限には数えない） */
  clips?: { count: number; bytes: number };
};

const storageKey = ['storage'] as const;

/** 録画の合計と上限 */
export const useStorageStatus = () =>
  useQuery({
    queryKey: storageKey,
    queryFn: () => request<StorageStatus>('/api/kagami/storage'),
    refetchInterval: 60 * 1000,
  });

export const useUpdateStorageLimit = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (limit: StorageLimit) =>
      request<StorageStatus>('/api/kagami/storage', json('PUT', limit)),
    onSuccess: (data) => client.setQueryData(storageKey, data),
  });
};

/** 上限を超えていて新しい予約を受け付けないとき、その理由 */
export const reserveBlockedReason = (status: StorageStatus | undefined) =>
  status?.over && status.limit.action === 'block' ? t('storage.over.reserveBlocked') : undefined;
