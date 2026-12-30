import {
  keepPreviousData,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';
import { useMemo } from 'react';
import { t } from '../../i18n/index.ts';
import { HOUR_MS } from '../../lib/time.ts';
import { foldersKey, ruleFoldersKey, trashKey } from '../kagami/keys.ts';
import { createReserveKey, ownersKey, rememberOwner } from '../kagami/owners.ts';
import { json, request } from '../kagami/request.ts';
import { epg, type ReserveLists } from './client';
import { epgErrorMessage } from './errors.ts';
import type { components } from './schema';

type RuleOption = components['schemas']['AddRuleOption'];
type SearchOption = components['schemas']['RuleSearchOption'];
/** 有効な放送波（config から取る） */
type ManualReserveOption = components['schemas']['ManualReserveOption'];
type Broadcast = components['schemas']['Config']['broadcast'];

/** 一覧 API の既定の件数は 24 件なので、まとめて取る件数を明示する */
const LIST_LIMIT = 1000;

/** openapi-fetch の結果からエラーを例外にして data を取り出す */
const unwrap = <T>(result: { data?: T; error?: unknown; response: Response }): T => {
  if (result.error !== undefined || result.data === undefined) {
    throw new Error(epgErrorMessage(result.error, result.response));
  }
  return result.data;
};

/** 本文を返さない API（PUT / DELETE）の成否を確かめる */
const ensureOk = (result: { error?: unknown; response: Response }) => {
  if (!result.response.ok) throw new Error(epgErrorMessage(result.error, result.response));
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
  broadcasting: ['broadcasting'] as const,
  videoDuration: (videoFileId: number | undefined) => ['videoDuration', videoFileId] as const,
  recordingFileStart: (videoFileId: number | undefined) =>
    ['recordingFileStart', videoFileId] as const,
  recentPrograms: (startAt: number) => ['recentPrograms', startAt] as const,
};

/** startAt〜endAt の番組表（有効な放送波のチャンネルだけ） */
const fetchSchedules = async (broadcast: Broadcast, startAt: number, endAt: number) =>
  unwrap(
    await epg.GET('/schedules', {
      params: { query: { startAt, endAt, isHalfWidth: true, ...broadcast } },
    }),
  );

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

/** チャンネル ID → 名前。チャンネル一覧がまだ取れていなければ空の Map */
export const useChannelNames = () => {
  const channels = useChannels();
  return useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );
};

/**
 * 番組表を 1 日ずつ取る。wanted が false の日は取りに行かない（取得済みならキャッシュを返す）。
 * 結果は days と同じ順番
 */
export const useScheduleDays = (
  days: readonly number[],
  dayLength: number,
  wanted: (day: number) => boolean,
) => {
  const config = useConfig();
  const broadcast = config.data?.broadcast;
  return useQueries({
    queries: days.map((day) => ({
      queryKey: queryKeys.schedules(day, day + dayLength),
      enabled: broadcast !== undefined && wanted(day),
      staleTime: 5 * 60 * 1000,
      queryFn: async () => {
        if (!broadcast) throw new Error(t('error.noConfig'));
        return fetchSchedules(broadcast, day, day + dayLength);
      },
    })),
    // 結果の配列は毎回作り直されるので、データだけを取り出して変わったときだけ別の参照にする
    combine: scheduleData,
  });
};

const scheduleData = <T>(results: readonly { data?: T; error: Error | null }[]) => ({
  data: results.map((result) => result.data),
  error: results.find((result) => result.error)?.error ?? undefined,
});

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

/** 予約するもの。番組か、チャンネルと時刻（番組表にない放送や、番組の前後も録るとき） */
type ReserveTarget = Required<
  Pick<ManualReserveOption, 'programId'> | Pick<ManualReserveOption, 'timeSpecifiedOption'>
>;

export const useAddReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationKey: createReserveKey,
    mutationFn: async (target: ReserveTarget) =>
      unwrap(await epg.POST('/reserves', { body: { ...target, allowEndLack: true } })),
    onSuccess: ({ reserveId }) => rememberOwner('reserves', reserveId),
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
      ensureOk(result);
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
      if (ruleId === undefined) throw new Error(t('error.noRuleId'));
      return unwrap(await epg.GET('/rules/{ruleId}', { params: { path: { ruleId } } }));
    },
  });

/** 除外した予約を元に戻す */
export const useUnskipReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (reserveId: number) => {
      const result = await epg.DELETE('/reserves/{reserveId}/skip', {
        params: { path: { reserveId } },
      });
      ensureOk(result);
    },
    onSettled: invalidate,
  });
};

/** 重複（ルールが同じ番組を録画済みとみなしたもの）を解除して、録画する */
export const useUnoverlapReserve = () => {
  const invalidate = useInvalidateReserves();
  return useMutation({
    mutationFn: async (reserveId: number) => {
      const result = await epg.DELETE('/reserves/{reserveId}/overlap', {
        params: { path: { reserveId } },
      });
      ensureOk(result);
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
      if (!option) throw new Error(t('error.noSearchOption'));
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
    mutationKey: createReserveKey,
    mutationFn: async ({ ruleId, rule }: { ruleId?: number; rule: RuleOption }) => {
      if (ruleId === undefined) {
        const created = unwrap(await epg.POST('/rules', { body: rule })).ruleId;
        rememberOwner('rules', created);
        return created;
      }
      const result = await epg.PUT('/rules/{ruleId}', {
        params: { path: { ruleId } },
        body: rule,
      });
      ensureOk(result);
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
      const result = enable
        ? await epg.PUT('/rules/{ruleId}/enable', params)
        : await epg.PUT('/rules/{ruleId}/disable', params);
      ensureOk(result);
    },
    onSettled: invalidate,
  });
};

/**
 * ルールを ids の順に並べ替える（ids は一覧のルールを並べたい順にしたもの）。
 * EPGStation はルール ID の小さいルールを優先するので、server は ID はそのままに中身を移す。
 * 作成者とフォルダの指定も一緒に移る
 */
export const useSaveRuleOrder = () => {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateRules();
  return useMutation({
    mutationFn: (ids: number[]) => request<void>('/api/kagami/rules/order', json('PUT', { ids })),
    onSettled: () =>
      Promise.all([
        invalidate(),
        queryClient.invalidateQueries({ queryKey: ownersKey }),
        queryClient.invalidateQueries({ queryKey: ruleFoldersKey }),
      ]),
  });
};

export const useDeleteRule = () => {
  const invalidate = useInvalidateRules();
  return useMutation({
    mutationFn: async (ruleId: number) => {
      const result = await epg.DELETE('/rules/{ruleId}', { params: { path: { ruleId } } });
      ensureOk(result);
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

/** 録画の情報。enabled でなければ聞かない（TV が録画を流していないときなど） */
export const useRecorded = (recordedId: number, enabled = true) =>
  useQuery({
    queryKey: [...queryKeys.recorded, recordedId],
    queryFn: () => fetchRecorded(recordedId),
    enabled,
  });

const fetchRecorded = async (recordedId: number) =>
  unwrap(
    await epg.GET('/recorded/{recordedId}', {
      params: { path: { recordedId }, query: { isHalfWidth: true } },
    }),
  );

/** ID を指定した録画（マイ録画・お気に入り）。消えた録画は除き、新しい順に並べる */
export const useRecordedByIds = (ids: number[] | undefined) =>
  useQueries({
    queries: (ids ?? []).map((recordedId) => ({
      queryKey: [...queryKeys.recorded, recordedId],
      queryFn: () => fetchRecorded(recordedId),
      retry: false,
    })),
    combine: (results) => ({
      isPending: ids === undefined || results.some((r) => r.isPending),
      records: results
        .flatMap((r) => (r.data ? [r.data] : []))
        .sort((a, b) => b.startAt - a.startAt),
    }),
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
      const result = protect
        ? await epg.PUT('/recorded/{recordedId}/protect', params)
        : await epg.PUT('/recorded/{recordedId}/unprotect', params);
      ensureOk(result);
    },
    onSettled: invalidate,
  });
};

/** 録画を削除する。Kagami の server がゴミ箱に入れ、期限が過ぎたら録画ファイルごと消す */
export const useDeleteRecorded = () => {
  const queryClient = useQueryClient();
  const invalidate = useInvalidateRecorded();
  return useMutation({
    mutationFn: async (recordedId: number) => {
      const result = await epg.DELETE('/recorded/{recordedId}', {
        params: { path: { recordedId } },
      });
      ensureOk(result);
    },
    // 消した録画は取り直さない（404 のリトライで、呼び出し側の onSuccess が数秒遅れる）
    onSuccess: (_, recordedId) =>
      queryClient.removeQueries({ queryKey: [...queryKeys.recorded, recordedId], exact: true }),
    // 一覧の取り直しは待たない。待つと削除後の画面遷移が遅れる
    onSettled: () => {
      void invalidate();
      void queryClient.invalidateQueries({ queryKey: trashKey });
      void queryClient.invalidateQueries({ queryKey: foldersKey });
    },
  });
};

export const useBroadcasting = () =>
  useQuery({
    queryKey: queryKeys.broadcasting,
    queryFn: async () =>
      unwrap(
        await epg.GET('/schedules/broadcasting', { params: { query: { isHalfWidth: true } } }),
      ),
    refetchInterval: 60 * 1000,
  });

/** 動画ファイルのいまの長さ（秒） */
const fetchVideoDuration = async (videoFileId: number) =>
  unwrap(await epg.GET('/videos/{videoFileId}/duration', { params: { path: { videoFileId } } }))
    .duration;

export const useVideoDuration = (videoFileId: number | undefined) =>
  useQuery({
    queryKey: queryKeys.videoDuration(videoFileId),
    enabled: videoFileId !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      if (videoFileId === undefined) throw new Error(t('error.noVideoFileId'));
      return fetchVideoDuration(videoFileId);
    },
  });

/** 録画中の番組 */
export const useRecording = () =>
  useQuery({
    queryKey: [...queryKeys.recorded, 'recording'],
    queryFn: async () =>
      unwrap(
        await epg.GET('/recording', {
          params: { query: { isHalfWidth: true, limit: LIST_LIMIT } },
        }),
      ).records,
    refetchInterval: 60 * 1000,
  });

/**
 * 録画中のファイルの先頭の放送時刻（ミリ秒）。いまの長さから見積もる（ffprobe の長さなので 1〜2 秒ずれることがある）。
 * 先頭は変わらないので、1 度だけ求める
 */
export const useRecordingFileStart = (videoFileId: number | undefined) =>
  useQuery({
    queryKey: queryKeys.recordingFileStart(videoFileId),
    enabled: videoFileId !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      if (videoFileId === undefined) throw new Error(t('error.noVideoFileId'));
      return Date.now() - (await fetchVideoDuration(videoFileId)) * 1000;
    },
  });

/** 番組表の取り直しをまとめる単位（この間は同じ範囲を取るので、キャッシュが効く） */
const RECENT_PROGRAMS_STEP = 10 * 60 * 1000;

/**
 * チャンネルの since からいままで（と少し先）の番組。ライブの再生バーに番組の切れ目を出すのに使う
 */
export const useRecentPrograms = (channelId: number | undefined, since: number) =>
  useQuery({
    ...useRecentSchedulesOptions(since),
    select: (schedules) =>
      schedules
        .find((s) => s.channel.id === channelId)
        ?.programs.map((p) => ({ startAt: p.startAt, endAt: p.endAt, name: p.name })),
  });

/** チャンネルの since からいままでに終わった番組（新しい順）。視聴したときの映像から保存する番組を選ぶのに使う */
export const useRecentEndedPrograms = (channelId: number | undefined, since: number) =>
  useQuery({
    ...useRecentSchedulesOptions(since),
    select: (schedules) =>
      schedules
        .find((s) => s.channel.id === channelId)
        ?.programs.filter((p) => p.endAt <= Date.now())
        .sort((a, b) => b.startAt - a.startAt),
  });

/** since から少し先までの番組表を取る query（useRecentPrograms・useRecentEndedPrograms で同じものを使う） */
const useRecentSchedulesOptions = (since: number) => {
  const config = useConfig();
  const broadcast = config.data?.broadcast;
  const startAt = Math.floor(since / RECENT_PROGRAMS_STEP) * RECENT_PROGRAMS_STEP;
  // since から 3 時間ぶんと、いま放送中の番組の終わりまで入るように少し先まで取る
  const endAt = startAt + 5 * HOUR_MS;
  return {
    queryKey: queryKeys.recentPrograms(startAt),
    enabled: broadcast !== undefined,
    staleTime: RECENT_PROGRAMS_STEP,
    queryFn: async () => {
      if (!broadcast) throw new Error(t('error.noConfig'));
      return fetchSchedules(broadcast, startAt, endAt);
    },
  };
};
