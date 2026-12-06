import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/** トップページで流すチャンネル。全員に同じものを返す（1 本のチューナーを取り合わないように） */
type HomeChannel = {
  channelId: number;
  reason: 'viewing' | 'recording' | 'last' | 'default' | 'none';
};

export const useHomeChannel = () =>
  useQuery({
    queryKey: ['home'],
    queryFn: () => request<HomeChannel>('/api/kagami/home'),
    refetchInterval: 15 * 1000,
  });
