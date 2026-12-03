import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { epg, type ReserveLists } from './client';

/** openapi-fetch の結果からエラーを例外にして data を取り出す */
const unwrap = <T>(result: { data?: T; error?: unknown; response: Response }): T => {
  if (result.error !== undefined || result.data === undefined) {
    const message =
      typeof result.error === 'object' && result.error !== null && 'message' in result.error
        ? String(result.error.message)
        : `${result.response.status} ${result.response.statusText}`;
    throw new Error(`EPGStation: ${message}`);
  }
  return result.data;
};

export const queryKeys = {
  config: ['config'] as const,
  channels: ['channels'] as const,
  schedules: (startAt: number, endAt: number) => ['schedules', startAt, endAt] as const,
  reserves: ['reserves'] as const,
  reserveLists: ['reserveLists'] as const,
};

const useConfig = () =>
  useQuery({
    queryKey: queryKeys.config,
    queryFn: async () => unwrap(await epg.GET('/config')),
    staleTime: Number.POSITIVE_INFINITY,
  });

export const useChannels = () =>
  useQuery({
    queryKey: queryKeys.channels,
    queryFn: async () => unwrap(await epg.GET('/channels')),
    staleTime: Number.POSITIVE_INFINITY,
  });

export const useSchedules = (startAt: number, endAt: number) => {
  const config = useConfig();
  const broadcast = config.data?.broadcast;

  return useQuery({
    queryKey: queryKeys.schedules(startAt, endAt),
    enabled: broadcast !== undefined,
    queryFn: async () => {
      if (!broadcast) throw new Error('config が未取得です');
      return unwrap(
        await epg.GET('/schedules', {
          params: { query: { startAt, endAt, isHalfWidth: true, ...broadcast } },
        }),
      );
    },
  });
};

export const useReserves = () =>
  useQuery({
    queryKey: queryKeys.reserves,
    queryFn: async () =>
      unwrap(await epg.GET('/reserves', { params: { query: { type: 'all', isHalfWidth: true } } })),
  });

/** 指定範囲の予約を programId から引けるようにする */
export const useReserveLists = (startAt: number, endAt: number) =>
  useQuery({
    queryKey: [...queryKeys.reserveLists, startAt, endAt],
    queryFn: async () => {
      const data = unwrap(
        await epg.GET('/reserves/lists', { params: { query: { startAt, endAt } } }),
      );
      // 仕様と実際のレスポンスの形が違うので、ここで実際の形に読み替える
      return data as unknown as ReserveLists;
    },
  });

const useInvalidateReserves = () => {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.reserves }),
      queryClient.invalidateQueries({ queryKey: queryKeys.reserveLists }),
    ]);
};

export const useAddReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (programId: number) =>
      unwrap(await epg.POST('/reserves', { body: { programId, allowEndLack: true } })),
    onSettled: invalidate,
  });
};

export const useDeleteReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (reserveId: number) => {
      const result = await epg.DELETE('/reserves/{reserveId}', {
        params: { path: { reserveId } },
      });
      if (!result.response.ok) {
        throw new Error(`EPGStation: ${result.response.status} ${result.response.statusText}`);
      }
    },
    onSettled: invalidate,
  });
};
