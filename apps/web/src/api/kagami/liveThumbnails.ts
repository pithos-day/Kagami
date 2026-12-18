import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** 放送中の番組のサムネイル。at は取った時刻（ミリ秒） */
export type LiveThumbnail = { channelId: number; at: number };

/**
 * server が集めた放送中の番組のサムネイルの一覧。集めていなければ空。
 * server はチャンネルごとに 1 分おきに取り直すので、それより少し短い間隔で読み直す
 */
export const useLiveThumbnails = () =>
  useQuery({
    queryKey: ['liveThumbnails'],
    queryFn: () => request<{ thumbnails: LiveThumbnail[] }>('/api/kagami/live-thumbnails'),
    select: (data) => data.thumbnails,
    refetchInterval: 20 * 1000,
  });

/** サムネイルの画像の URL。取った時刻を付けて、取り直されたら読み直させる */
export const liveThumbnailUrl = ({ channelId, at }: LiveThumbnail) =>
  `/api/kagami/live-thumbnails/${channelId}?t=${at}`;

/** 集めるかどうか。auto はチューナーが 2 本以上あるときだけ */
export const LIVE_THUMBNAIL_MODES = ['auto', 'on', 'off'] as const;
export type LiveThumbnailMode = (typeof LIVE_THUMBNAIL_MODES)[number];

type LiveThumbnailSettings = { mode: LiveThumbnailMode };
const settingsKey = ['liveThumbnailSettings'] as const;

/** 放送中の番組のサムネイルを集めるか（アプリの設定。管理者だけ） */
export const useLiveThumbnailSettings = () =>
  useQuery({
    queryKey: settingsKey,
    queryFn: () => request<LiveThumbnailSettings>('/api/kagami/live-thumbnail-settings'),
  });

export const useUpdateLiveThumbnailSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (settings: LiveThumbnailSettings) =>
      request<LiveThumbnailSettings>('/api/kagami/live-thumbnail-settings', json('PUT', settings)),
    onSuccess: (data) => {
      client.setQueryData(settingsKey, data);
      // 止めたらすぐ一覧から消し、始めたら取れ次第出す
      void client.invalidateQueries({ queryKey: ['liveThumbnails'] });
    },
  });
};
