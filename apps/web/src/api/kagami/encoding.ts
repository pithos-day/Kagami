import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** エンコーダー。vaapi は GPU（h264_vaapi）、software は CPU（libx264） */
export type Encoder = 'vaapi' | 'software';

/** 再生バーの画像を事前に作るか（prebuilt）、カーソルを合わせたときに 1 枚ずつ作るか（ondemand） */
export type PreviewMode = 'prebuilt' | 'ondemand';

/** H.264 の変換設定（server の store.Encoding）。再生（HLS）と録画の保存用の mp4 を別々に決める */
export type Encoding = {
  live: {
    encoder: Encoder;
    profile: string;
    deinterlace: string;
    preset: string;
    qualities: { name: string; videoBitrateKbps: number; audioBitrateKbps: number }[];
  };
  archive: {
    encoder: Encoder;
    profile: string;
    deinterlace: string;
    preset: string;
    crf: number;
    qp: number;
    audioBitrateKbps: number;
    subAudioBitrateKbps: number;
  };
  preview: { recorded: PreviewMode; live: PreviewMode };
};

/** transcoder がいま使っている設定（起動したときに読んだもの） */
type ActiveEncoding = {
  settings: Encoding;
  /** server から読めずに既定の値で動いているとき、その理由 */
  error?: string;
  /** 正しくなかったので既定の値にした項目 */
  fixed?: string[];
  /** GPU を使えるか */
  hwaccel: Encoder;
  /** GPU を選んだのに使えず、CPU で変換しているものの説明 */
  notes?: string[];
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
