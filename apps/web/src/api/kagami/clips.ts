import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { trashKey } from './keys.ts';
import { json, request } from './request.ts';

/** クリップ（server の clipView）。お気に入りは数と、自分がお気に入りにしたか */
export type Clip = {
  id: string;
  title: string;
  /** 作ったユーザーの ID */
  owner: string;
  createdAt: number;
  state: 'encoding' | 'ready' | 'failed';
  error?: string;
  source: 'live' | 'recorded';
  recordedId?: number;
  channelId: number;
  programName: string;
  /** 切り出した区間の放送時刻 */
  startAt: number;
  endAt: number;
  /** mp4 の長さ（秒）と大きさ（バイト）。できてから入る */
  duration?: number;
  size?: number;
  /** 保存した実況コメントの数 */
  comments?: number;
  favorites: number;
  favorite: boolean;
  /** ゴミ箱に入れた時刻と、自動で完全に削除する時刻（ゴミ箱のときだけ） */
  trashedAt?: number;
  purgeAt?: number;
};

/** ライブで見た区間から作る。画質と音声は見ていたもの（巻き戻し用のセグメントのキー） */
export type LiveClipRequest = {
  title: string;
  source: 'live';
  channelId: number;
  quality: string;
  audio: string;
  from: number;
  to: number;
  programName: string;
  jikkyoId?: string;
};

/** 録画のファイルの start〜end 秒から作る。at は start の放送時刻（コメントを合わせる） */
export type RecordedClipRequest = {
  title: string;
  source: 'recorded';
  recordedId: number;
  videoFileId: number;
  start: number;
  end: number;
  at: number;
};

const clipsKey = ['clips'] as const;
const clipKey = (id: string) => ['clips', id] as const;

export const clipVideoUrl = (id: string) => `/api/kagami/clips/${id}/video`;
export const clipThumbnailUrl = (id: string) => `/api/kagami/clips/${id}/thumbnail`;

/** ゴミ箱にないクリップ。作っている途中のものがあれば、できるまで読み直す */
export const useClips = () =>
  useQuery({
    queryKey: clipsKey,
    queryFn: () => request<{ clips: Clip[] }>('/api/kagami/clips'),
    select: (data) => data.clips,
    refetchInterval: (query) =>
      query.state.data?.clips.some((c) => c.state === 'encoding') ? 3000 : false,
  });

/** 1 本のクリップ。作っている途中なら、できるまで読み直す */
export const useClip = (id: string) =>
  useQuery({
    queryKey: clipKey(id),
    queryFn: () => request<Clip>(`/api/kagami/clips/${id}`),
    refetchInterval: (query) => (query.state.data?.state === 'encoding' ? 2000 : false),
  });

const useInvalidateClips = () => {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: clipsKey }),
      client.invalidateQueries({ queryKey: trashKey }),
      client.invalidateQueries({ queryKey: ['storage'] }),
    ]);
};

/** クリップを作る。server はすぐ返し（作っている途中）、できあがりは一覧や個別の取得で分かる */
export const useCreateClip = () => {
  const invalidate = useInvalidateClips();
  return useMutation({
    mutationFn: (body: LiveClipRequest | RecordedClipRequest) =>
      request<Clip>('/api/kagami/clips', json('POST', body)),
    onSettled: invalidate,
  });
};

/** タイトルを変える（作った人と管理者だけ） */
export const useRenameClip = () => {
  const client = useQueryClient();
  const invalidate = useInvalidateClips();
  return useMutation({
    mutationFn: ({ id, title }: { id: string; title: string }) =>
      request<Clip>(`/api/kagami/clips/${id}`, json('PATCH', { title })),
    onSuccess: (clip) => client.setQueryData(clipKey(clip.id), clip),
    onSettled: invalidate,
  });
};

/** ゴミ箱に入れる（作った人と管理者だけ） */
export const useTrashClip = () => {
  const invalidate = useInvalidateClips();
  return useMutation({
    mutationFn: (id: string) => request<void>(`/api/kagami/clips/${id}`, { method: 'DELETE' }),
    onSettled: invalidate,
  });
};

/** ゴミ箱から戻す */
export const useRestoreClip = () => {
  const invalidate = useInvalidateClips();
  return useMutation({
    mutationFn: (id: string) =>
      request<void>(`/api/kagami/trash/clips/${id}/restore`, { method: 'POST' }),
    onSettled: invalidate,
  });
};

/** ゴミ箱のクリップを今すぐ完全に削除する。元に戻せない */
export const usePurgeClip = () => {
  const invalidate = useInvalidateClips();
  return useMutation({
    mutationFn: (id: string) =>
      request<void>(`/api/kagami/trash/clips/${id}`, { method: 'DELETE' }),
    onSettled: invalidate,
  });
};

/** お気に入りにする・外す。押してすぐ表示に反映する */
export const useSetClipFavorite = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, on }: { id: string; on: boolean }) =>
      request<void>(`/api/kagami/clips/${id}/favorite`, { method: on ? 'PUT' : 'DELETE' }),
    onMutate: async ({ id, on }) => {
      await client.cancelQueries({ queryKey: clipsKey });
      const list = client.getQueryData<{ clips: Clip[] }>(clipsKey);
      const one = client.getQueryData<Clip>(clipKey(id));
      if (list)
        client.setQueryData(clipsKey, {
          clips: list.clips.map((c) => (c.id === id ? toggleClipFavorite(c, on) : c)),
        });
      if (one) client.setQueryData(clipKey(id), toggleClipFavorite(one, on));
      return { list, one };
    },
    onError: (_error, { id }, context) => {
      if (context?.list) client.setQueryData(clipsKey, context.list);
      if (context?.one) client.setQueryData(clipKey(id), context.one);
    },
    onSettled: () => client.invalidateQueries({ queryKey: clipsKey }),
  });
};

const toggleClipFavorite = (clip: Clip, on: boolean): Clip =>
  clip.favorite === on
    ? clip
    : { ...clip, favorite: on, favorites: Math.max(0, clip.favorites + (on ? 1 : -1)) };
