import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { epg, type ReserveLists, type StreamConfig } from './client';
import type { components } from './schema';

type RuleOption = components['schemas']['AddRuleOption'];
type SearchOption = components['schemas']['RuleSearchOption'];

/** 一覧 API の既定の件数は 24 件なので、まとめて取る件数を明示する */
const LIST_LIMIT = 1000;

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

/** 本文を返さない API（PUT / DELETE）の成否を確かめる */
const ensureOk = (response: Response) => {
  if (!response.ok) throw new Error(`EPGStation: ${response.status} ${response.statusText}`);
};

export const queryKeys = {
  config: ['config'] as const,
  channels: ['channels'] as const,
  schedules: (startAt: number, endAt: number) => ['schedules', startAt, endAt] as const,
  reserves: ['reserves'] as const,
  reserveLists: ['reserveLists'] as const,
  rules: ['rules'] as const,
  search: ['search'] as const,
  recorded: ['recorded'] as const,
  storages: ['storages'] as const,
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
      unwrap(
        await epg.GET('/reserves', {
          params: { query: { type: 'all', isHalfWidth: true, limit: LIST_LIMIT } },
        }),
      ),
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

/**
 * 予約を取り消す。ルールによる予約は消えずに「除外」になり、ルールが同じ番組を予約し直さなくなる
 */
export const useDeleteReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (reserveId: number) => {
      const result = await epg.DELETE('/reserves/{reserveId}', {
        params: { path: { reserveId } },
      });
      ensureOk(result.response);
    },
    onSettled: invalidate,
  });
};

export const useRules = () =>
  useQuery({
    queryKey: queryKeys.rules,
    // type を付けたときだけ reservesCnt（そのルールの予約件数）が返る
    queryFn: async () =>
      unwrap(await epg.GET('/rules', { params: { query: { limit: LIST_LIMIT, type: 'normal' } } })),
  });

export const useRule = (ruleId: number | undefined) =>
  useQuery({
    queryKey: [...queryKeys.rules, ruleId],
    enabled: ruleId !== undefined,
    queryFn: async () => {
      if (ruleId === undefined) throw new Error('ruleId がありません');
      return unwrap(await epg.GET('/rules/{ruleId}', { params: { path: { ruleId } } }));
    },
  });

/** 除外した予約を元に戻す */
export const useUnskipReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (reserveId: number) => {
      const { response } = await epg.DELETE('/reserves/{reserveId}/skip', {
        params: { path: { reserveId } },
      });
      ensureOk(response);
    },
    onSettled: invalidate,
  });
};

/** ルールの条件に一致する番組。入力中も前回の結果を表示したままにする */
export const useSearchPrograms = (option: SearchOption | undefined) =>
  useQuery({
    queryKey: [...queryKeys.search, option],
    enabled: option !== undefined,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      if (!option) throw new Error('検索条件がありません');
      return unwrap(
        await epg.POST('/schedules/search', { body: { option, isHalfWidth: true, limit: 300 } }),
      );
    },
  });

/** ルールを変えると EPGStation が予約を作り直すので、予約の表示も取り直す */
const useInvalidateRules = () => {
  const queryClient = useQueryClient();
  const invalidateReserves = useInvalidateReserves();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.rules }),
      invalidateReserves(),
    ]);
};

export const useSaveRule = () => {
  const invalidate = useInvalidateRules();
  return useMutation({
    mutationFn: async ({ ruleId, rule }: { ruleId?: number; rule: RuleOption }) => {
      if (ruleId === undefined) {
        return unwrap(await epg.POST('/rules', { body: rule })).ruleId;
      }
      const { response } = await epg.PUT('/rules/{ruleId}', {
        params: { path: { ruleId } },
        body: rule,
      });
      ensureOk(response);
      return ruleId;
    },
    onSettled: invalidate,
  });
};

export const useSetRuleEnabled = () => {
  const invalidate = useInvalidateRules();
  return useMutation({
    mutationFn: async ({ ruleId, enable }: { ruleId: number; enable: boolean }) => {
      const params = { params: { path: { ruleId } } };
      const { response } = enable
        ? await epg.PUT('/rules/{ruleId}/enable', params)
        : await epg.PUT('/rules/{ruleId}/disable', params);
      ensureOk(response);
    },
    onSettled: invalidate,
  });
};

export const useDeleteRule = () => {
  const invalidate = useInvalidateRules();
  return useMutation({
    mutationFn: async (ruleId: number) => {
      const { response } = await epg.DELETE('/rules/{ruleId}', { params: { path: { ruleId } } });
      ensureOk(response);
    },
    onSettled: invalidate,
  });
};

export const RECORDED_PAGE_SIZE = 24;

export const useRecordedList = ({ keyword, page }: { keyword: string; page: number }) =>
  useQuery({
    queryKey: [...queryKeys.recorded, 'list', keyword, page],
    placeholderData: keepPreviousData,
    queryFn: async () =>
      unwrap(
        await epg.GET('/recorded', {
          params: {
            query: {
              isHalfWidth: true,
              limit: RECORDED_PAGE_SIZE,
              offset: page * RECORDED_PAGE_SIZE,
              ...(keyword === '' ? {} : { keyword }),
            },
          },
        }),
      ),
  });

export const useRecorded = (recordedId: number) =>
  useQuery({
    queryKey: [...queryKeys.recorded, recordedId],
    queryFn: async () =>
      unwrap(
        await epg.GET('/recorded/{recordedId}', {
          params: { path: { recordedId }, query: { isHalfWidth: true } },
        }),
      ),
  });

export const useStorages = () =>
  useQuery({
    queryKey: queryKeys.storages,
    queryFn: async () => unwrap(await epg.GET('/storages')),
  });

const useInvalidateRecorded = () => {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.recorded }),
      queryClient.invalidateQueries({ queryKey: queryKeys.storages }),
    ]);
};

export const useSetRecordedProtected = () => {
  const invalidate = useInvalidateRecorded();
  return useMutation({
    mutationFn: async ({ recordedId, protect }: { recordedId: number; protect: boolean }) => {
      const params = { params: { path: { recordedId } } };
      const { response } = protect
        ? await epg.PUT('/recorded/{recordedId}/protect', params)
        : await epg.PUT('/recorded/{recordedId}/unprotect', params);
      ensureOk(response);
    },
    onSettled: invalidate,
  });
};

/** 録画を削除する。録画ファイルも消える */
export const useDeleteRecorded = () => {
  const invalidate = useInvalidateRecorded();
  return useMutation({
    mutationFn: async (recordedId: number) => {
      const { response } = await epg.DELETE('/recorded/{recordedId}', {
        params: { path: { recordedId } },
      });
      ensureOk(response);
    },
    onSettled: invalidate,
  });
};

/** HLS の画質の一覧。添字がそのまま API の mode になる */
export const useHlsModes = (kind: 'live' | 'recorded') => {
  const config = useConfig();
  const stream = config.data?.streamConfig as StreamConfig | undefined;
  const modes =
    kind === 'live' ? (stream?.live?.ts?.hls ?? stream?.live?.hls) : stream?.recorded?.ts?.hls;
  return modes ?? [];
};

export const useBroadcasting = () =>
  useQuery({
    queryKey: ['broadcasting'],
    queryFn: async () =>
      unwrap(
        await epg.GET('/schedules/broadcasting', { params: { query: { isHalfWidth: true } } }),
      ),
    refetchInterval: 60 * 1000,
  });

export const useVideoDuration = (videoFileId: number | undefined) =>
  useQuery({
    queryKey: ['videoDuration', videoFileId],
    enabled: videoFileId !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      if (videoFileId === undefined) throw new Error('videoFileId がありません');
      return unwrap(
        await epg.GET('/videos/{videoFileId}/duration', { params: { path: { videoFileId } } }),
      ).duration;
    },
  });
