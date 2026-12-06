import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/** チューナーを今使っている視聴と録画 */
export type TunerUsage = {
  viewers: { userId: string; channelId: number }[];
  recordings: { name: string; channelId: number; endAt: number }[];
};

export const useTunerUsage = () =>
  useQuery({
    queryKey: ['tuner'],
    queryFn: () => request<TunerUsage>('/api/kagami/tuner'),
    refetchInterval: 10 * 1000,
  });
