import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** 放送中の番組のサムネイル。at は取った時刻（ミリ秒） */
export type LiveThumbnail = { channelId: number; at: number };

/**
 * 受信が続けて悪いチャンネル（値は最後に悪かったときのもの）。サムネイルを取るついでに測ったもので、
 * 測っているのは「局」ではなく「局とそのとき空いていたチューナーの組」なので、チューナーの名前が付く
 */
export type ReceptionWarning = {
  channelId: number;
  /** bad: 受信できない・かなり弱い / weak: やや弱い */
  level: 'bad' | 'weak';
  /** failed: 映像を受け取れなかった / cn: C/N が低い */
  reason: 'failed' | 'cn';
  tuner?: string;
  /** C/N（dB）。読めなければない */
  cn?: number;
  at: number;
};

/**
 * server が集めた放送中の番組のサムネイルの一覧と、受信が続けて悪いチャンネル。集めていなければどちらも空。
 * server はチャンネルごとに 1 分おきに取り直すので、それより少し短い間隔で読み直す
 */
export const useLiveThumbnails = () =>
  useQuery({
    queryKey: ['liveThumbnails'],
    queryFn: () =>
      request<{ thumbnails: LiveThumbnail[]; reception: ReceptionWarning[] }>(
        '/api/kagami/live-thumbnails',
      ),
    refetchInterval: 20 * 1000,
  });

/** チャンネルとチューナーの組ごとの、最後にサムネイルを取ったときの受信状況 */
export type ReceptionSample = {
  channelId: number;
  at: number;
  /** 映像を取れたか */
  ok: boolean;
  tuner: string;
  cn?: number;
  packets: number;
  errors: number;
};

/** 組ごとの受信状況（管理者だけ。アンテナ設定に出す） */
export const useReceptionSamples = () =>
  useQuery({
    queryKey: ['receptionSamples'],
    queryFn: () => request<{ samples: ReceptionSample[] }>('/api/kagami/reception'),
    select: (data) => data.samples,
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
