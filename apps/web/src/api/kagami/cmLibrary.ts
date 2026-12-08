import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** 人の判定。空はまだ判定していない */
export type CmVerdict = '' | 'cm' | 'notCm';

/** 録画から集めた CM 1 本（transcoder の cmlibrary.Entry。試験的な機能、管理者だけ） */
export type CmLibraryEntry = {
  id: string;
  /** 長さ（秒） */
  duration: number;
  /** 流れた番組（番組名をまとめたもの）と局（network_id） */
  programs: string[];
  networks: number[];
  /** 流れた回数と、最初と最後に流れた放送時刻 */
  airings: number;
  firstAiredAt: number;
  lastAiredAt: number;
  verdict: CmVerdict;
  judgedAt?: number;
  /** 最初に切り出した録画（ファイルの先頭からの秒） */
  origin: {
    recordedId: number;
    videoFileId: number;
    channelId: number;
    programName: string;
    start: number;
    end: number;
  };
  /** 映像の前後の余白（秒）。映像がなければ hasVideo が false */
  padding: number;
  hasVideo: boolean;
  createdAt: number;
};

const cmLibraryKey = ['cmLibrary'] as const;

export const cmVideoUrl = (id: string) => `/api/kagami/cm-library/${id}/video`;
export const cmThumbnailUrl = (id: string) => `/api/kagami/cm-library/${id}/thumbnail`;

/** 集めた CM。録画から集めている間に増えるので、ときどき読み直す */
export const useCmLibrary = (enabled: boolean) =>
  useQuery({
    queryKey: cmLibraryKey,
    queryFn: () => request<{ entries: CmLibraryEntry[] }>('/api/kagami/cm-library'),
    select: (data) => data.entries,
    enabled,
    refetchInterval: 60_000,
  });

/** CM か CM でないか判定する。押してすぐ一覧に反映する */
export const useJudgeCm = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, verdict }: { id: string; verdict: CmVerdict }) =>
      request<CmLibraryEntry>(`/api/kagami/cm-library/${id}/verdict`, json('PUT', { verdict })),
    onSuccess: (entry) => {
      const list = client.getQueryData<{ entries: CmLibraryEntry[] }>(cmLibraryKey);
      if (list)
        client.setQueryData(cmLibraryKey, {
          entries: list.entries.map((e) => (e.id === entry.id ? entry : e)),
        });
    },
  });
};
