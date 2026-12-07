import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** H.264 の変換設定（server の store.Encoding）。再生と保存用の mp4 で、プロファイルとインターレース解除は共通 */
export type Encoding = {
  profile: string;
  deinterlace: string;
  live: {
    preset: string;
    qualities: { name: string; videoBitrateKbps: number; audioBitrateKbps: number }[];
  };
  archive: {
    preset: string;
    crf: number;
    audioBitrateKbps: number;
    subAudioBitrateKbps: number;
  };
};

/** transcoder がいま使っている設定（起動したときに読んだもの） */
type ActiveEncoding = {
  settings: Encoding;
  /** server から読めずに既定の値で動いているとき、その理由 */
  error?: string;
  /** 正しくなかったので既定の値にした項目 */
  fixed?: string[];
  hwaccel: 'vaapi' | 'software';
};

type EncodingStatus = {
  saved: Encoding;
  defaults: Encoding;
  /** transcoder に届かなければ null */
  active: ActiveEncoding | null;
  activeError?: string;
};

const encodingKey = ['encoding'] as const;

export const useEncoding = () =>
  useQuery({
    queryKey: encodingKey,
    queryFn: () => request<EncodingStatus>('/api/kagami/encoding'),
  });

export const useUpdateEncoding = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (encoding: Encoding) =>
      request<EncodingStatus>('/api/kagami/encoding', json('PUT', encoding)),
    onSuccess: (data) => client.setQueryData(encodingKey, data),
  });
};
