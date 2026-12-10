import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import type { Person } from './auth.ts';
import { json, request } from './request.ts';

/**
 * テレビにつないだ視聴用ページ（/tv）と、スマホからの操作（/remote）の API。
 * TV の状態は server が SSE で送り直すので、受け取るたびにキャッシュを置き換える
 */

export type TvSettings = {
  /** 0〜100（%） */
  volume: number;
  muted?: boolean;
  captions?: boolean;
  comments?: boolean;
};

/** 視聴用ページが報告した再生の状態 */
export type TvPlayback = {
  status: 'starting' | 'playing' | 'error';
  error?: string;
  channelId: number;
};

export type Tv = {
  id: string;
  name: string;
  /** 視聴用ページが開いていて、server とつながっているか */
  connected: boolean;
  power: boolean;
  channelId?: number;
  /** 電源を入れたかチャンネルを変えた人。視聴履歴はこの人に付く */
  operator?: Person;
  settings: TvSettings;
  playback?: TvPlayback;
  /** TV が自分で動いたときの知らせ（録画中のチャンネルへ移したなど） */
  notice?: string;
};

/** スマホからの操作。指定した項目だけを変える */
export type TvControl = Partial<{
  power: boolean;
  channelId: number;
  volume: number;
  muted: boolean;
  captions: boolean;
  comments: boolean;
}>;

const tvsKey = ['tvs'] as const;

/** server からの SSE を受ける（同じ URL は 1 本だけつなぎ、使う画面が全部閉じたら切る） */
const streams = new Map<string, { source: EventSource; users: number }>();

export const subscribeEvents = <T>(url: string, onData: (data: T) => void) => {
  let entry = streams.get(url);
  if (!entry) {
    entry = { source: new EventSource(url), users: 0 };
    streams.set(url, entry);
  }
  entry.users++;
  const { source } = entry;
  const listener = (event: MessageEvent<string>) => onData(JSON.parse(event.data) as T);
  source.addEventListener('message', listener);
  return () => {
    source.removeEventListener('message', listener);
    const current = streams.get(url);
    if (current && --current.users <= 0) {
      current.source.close();
      streams.delete(url);
    }
  };
};

/** 登録した TV と状態。開いているあいだは変わるたびに更新する */
export const useTvs = () => {
  const client = useQueryClient();
  useEffect(
    () =>
      subscribeEvents<Tv[]>('/api/kagami/tvs/events', (tvs) => client.setQueryData(tvsKey, tvs)),
    [client],
  );
  return useQuery({
    queryKey: tvsKey,
    queryFn: () => request<Tv[]>('/api/kagami/tvs'),
    staleTime: Number.POSITIVE_INFINITY,
  });
};

const useTvMutation = <V, R>(fn: (vars: V) => Promise<R>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => client.invalidateQueries({ queryKey: tvsKey }),
  });
};

export const useControlTv = () =>
  useTvMutation(({ id, control }: { id: string; control: TvControl }) =>
    request<Tv>(`/api/kagami/tvs/${encodeURIComponent(id)}/control`, json('POST', control)),
  );

/** TV の画面に出ているコードで登録する（管理者だけ） */
export const useRegisterTv = () =>
  useTvMutation((body: { code: string; name: string }) =>
    request<Tv>('/api/kagami/tvs', json('POST', body)),
  );

export const useRenameTv = () =>
  useTvMutation(({ id, name }: { id: string; name: string }) =>
    request<void>(`/api/kagami/tvs/${encodeURIComponent(id)}`, json('PATCH', { name })),
  );

export const useDeleteTv = () =>
  useTvMutation((id: string) =>
    request<void>(`/api/kagami/tvs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  );

// ---- 視聴用ページ（TV 自身）から使うもの ----

export type TvPairing = { id: string; code: string; expiresAt: number };

export const startTvPairing = () => request<TvPairing>('/api/tv/pairing', { method: 'POST' });

/** 登録されたか。期限が切れたら expired（404） */
export const pollTvPairing = async (id: string) => {
  const response = await fetch(`/api/tv/pairing/${encodeURIComponent(id)}`);
  const body = (await response.json().catch(() => ({}))) as { status?: string };
  return body.status === 'approved' || body.status === 'pending' ? body.status : 'expired';
};

/** 登録されていれば自分の状態、登録されていなければ undefined */
export const fetchTvSelf = async (): Promise<Tv | undefined> => {
  const response = await fetch('/api/tv/self');
  if (response.status === 401) return undefined;
  if (!response.ok) throw new Error(`${response.status} ${response.statusText}`);
  return (await response.json()) as Tv;
};

export const reportTvPlayback = (playback: TvPlayback) =>
  fetch('/api/tv/report', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(playback),
  }).catch(() => {});
