import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/** チューナーを今使っている視聴と録画 */
type TunerStatus = {
  viewers: { userId: string; channelId: number }[];
  recordings: { name: string; channelId: number; endAt: number }[];
};

export const useTunerStatus = () =>
  useQuery({
    queryKey: ['tuner'],
    queryFn: () => request<TunerStatus>('/api/kagami/tuner'),
    refetchInterval: 10 * 1000,
  });
