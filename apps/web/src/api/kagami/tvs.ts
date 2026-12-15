import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import type { Person } from './auth.ts';
import type { RecordedArchive } from './recorded.ts';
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

/** チューナーの受信状況（直近 10 秒。プレイヤーの Signal と同じ形） */
export type TvSignal = { packets: number; errors: number; idleSeconds: number };

/** 視聴用ページのデータ放送の状態。リモコンのデータ放送のボタンを押せるかを決める */
export type TvDatacast = {
  /** データ放送を出せない理由（データ放送のない番組など） */
  disabledReason?: string;
  /** 出しているか */
  open?: boolean;
  loaded?: boolean;
  visible?: boolean;
  /** 文書が使うキーのグループ */
  usedKeys?: string[];
};

/** 視聴用ページが報告した再生の状態 */
export type TvPlayback = {
  /** stalled は再生を始めたあとで、映像が進まなくなっている。ended は録画を終わりまで流した */
  status: 'starting' | 'playing' | 'stalled' | 'error' | 'ended';
  error?: string;
  /** 録画を流しているときは 0 */
  channelId: number;
  /** 流している録画（ライブならない） */
  recordedId?: number;
  /** ライブを流している画質。手元の画面は同じ画質で開き、transcoder の同じ変換を見る */
  quality?: string;
  signal?: TvSignal;
  datacast?: TvDatacast;
  /** 再生位置と一時停止。リモコンの再生バーに出す */
  transport?: TvTransport;
};

/**
 * 視聴用ページの再生位置。ライブも録画も放送時刻（Unix ミリ秒）で表す（PlaybackHandle と同じ）
 */
export type TvTransport = {
  /** いま映っている場面の放送時刻 */
  wall: number;
  paused?: boolean;
  /** ライブの最新を再生しているか（ライブだけ） */
  atLive?: boolean;
  /** 再生バーの範囲 */
  from: number;
  to: number;
  /** 再生できる区間 [from, to] */
  ranges?: [number, number][];
  /**
   * wall を読んでからのミリ秒。TV は報告するまでの時間を入れ、server は受け取ってから送るまでの時間を足す
   */
  age?: number;
  /**
   * wall を読んだときの server の時計（Unix ミリ秒）。手元の画面はこれで TV と同じ場面を流す。
   * TV が server の時計とのずれを求めるまではない
   */
  at?: number;
};

/** リモコンからの再生の操作。seq は操作するたびに増える */
export type TvCommand = {
  seq: number;
  action: 'seek' | 'pause' | 'play' | 'live';
  /** seek の行き先の放送時刻 */
  wall?: number;
};

/** TV で流している録画。スマホの録画のページから選ぶ */
export type TvRecorded = {
  id: number;
  videoFileId: number;
  name: string;
  /** 選んだ時刻。同じ録画を選び直したときも、TV はこれが変わったら開き直す */
  requestedAt: number;
  /** 選んだ人がどこまで見たか（秒）。TV はここから流す */
  position: number;
  /** 保存用のエンコードの記録（字幕・途切れた区間・ファイルの先頭の放送時刻） */
  archive?: Pick<
    RecordedArchive,
    | 'state'
    | 'tsVideoFileId'
    | 'encodedVideoFileId'
    | 'captions'
    | 'tsStartAt'
    | 'encodedStartAt'
    | 'gaps'
  >;
};

/** リモコンで押したデータ放送のキー。seq は押すたびに増える */
export type TvKey = { seq: number; key: number };

export type Tv = {
  id: string;
  name: string;
  /** 視聴用ページが開いていて、server とつながっているか */
  connected: boolean;
  power: boolean;
  /** 流しているチャンネル。録画を流しているときはない */
  channelId?: number;
  /** 流している録画。ライブのときはない */
  recorded?: TvRecorded;
  /** 電源を入れたか、チャンネルか録画を変えた人。視聴履歴はこの人に付く */
  operator?: Person;
  settings: TvSettings;
  /** TV の外観設定（保存した項目だけ。キーと値はアカウントに保存する設定と同じ）。古い server ではない */
  preferences?: Record<string, string>;
  playback?: TvPlayback;
  /** リモコンでデータ放送を出すようにしたか */
  datacastOpen?: boolean;
  /** リモコンで最後に押したデータ放送のキー */
  datacastKey?: TvKey;
  /** リモコンで最後にした再生の操作 */
  command?: TvCommand;
  /** TV につないだ端末のエージェント（kagami-tv）。つながっていなければない */
  agent?: { outdated?: boolean };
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
  /** データ放送を出すか */
  datacast: boolean;
  /** データ放送のキーを押す（RemoteKey） */
  datacastKey: number;
  /** ライブの代わりに録画を流す。position（秒）から流し、選んだ人の視聴位置にもする */
  recorded: { id: number; videoFileId: number; position: number };
  /** 再生の操作。seek は wall（放送時刻）へ動く */
  transport: Omit<TvCommand, 'seq'>;
}>;

const tvsKey = ['tvs'] as const;

/** SSE が切れてブラウザがつなぎ直すのをやめたとき（server の再起動中に 502 が返ったなど）に、つなぎ直すまでの時間 */
const REOPEN_MS = 5000;

type Stream = {
  source?: EventSource;
  timer?: ReturnType<typeof setTimeout>;
  listeners: Set<(data: string) => void>;
};

/**
 * server からの SSE を受ける。同じ URL は 1 本だけつなぎ、使う画面が全部閉じたら切る。
 * server はつながるたびに最初に全体を送るので、つなぎ直したら最新の状態に戻る
 */
const streams = new Map<string, Stream>();

const open = (url: string, stream: Stream) => {
  const source = new EventSource(url);
  stream.source = source;
  source.onmessage = (event: MessageEvent<string>) => {
    for (const listener of stream.listeners) listener(event.data);
  };
  source.onerror = () => {
    if (source.readyState !== EventSource.CLOSED) return;
    source.close();
    stream.timer = setTimeout(() => {
      if (streams.get(url) === stream) open(url, stream);
    }, REOPEN_MS);
  };
};

const subscribeEvents = <T>(url: string, onData: (data: T) => void) => {
  let stream = streams.get(url);
  if (!stream) {
    stream = { listeners: new Set() };
    streams.set(url, stream);
    open(url, stream);
  }
  const listener = (data: string) => onData(JSON.parse(data) as T);
  stream.listeners.add(listener);
  const current = stream;
  return () => {
    current.listeners.delete(listener);
    if (current.listeners.size > 0) return;
    clearTimeout(current.timer);
    current.source?.close();
    streams.delete(url);
  };
};

/**
 * 登録した TV と状態。live のあいだは server から受け取り続け、変わるたびに更新する
 * （トップページは見えているときだけつなぐ）
 */
export const useTvs = (live = true) => {
  const client = useQueryClient();
  useEffect(() => {
    if (!live) return;
    return subscribeEvents<Tv[]>('/api/kagami/tvs/events', (tvs) =>
      client.setQueryData(tvsKey, tvs),
    );
  }, [client, live]);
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

/** TV の外観設定を 1 項目だけ保存する。value が null なら既定に戻す */
export const putTvPreference = (id: string, key: string, value: string | null) =>
  request<void>(
    `/api/kagami/tvs/${encodeURIComponent(id)}/preferences/${encodeURIComponent(key)}`,
    value === null ? { method: 'DELETE' } : json('PUT', { value }),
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
