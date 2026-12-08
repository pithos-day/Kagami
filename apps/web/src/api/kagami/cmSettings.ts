import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

/** CM の検出の設定（管理者だけ）。範囲は lib/cmSettings.ts */
export type CmSettings = {
  /** まだ判定していない CM も、指紋で CM を見つけるのに使うか */
  useUnjudged: boolean;
  /** 判定していない CM を使うのに要る、流れた番組の数 */
  minPrograms: number;
  /** 録画から CM を集める本数の 1 時間あたりの上限（0 なら集めない） */
  harvestParallel: number;
  /** CM を集めるときの ffmpeg のスレッドの上限（1 でおよそ 1 コア） */
  harvestThreads: number;
};

const cmSettingsKey = ['cmSettings'] as const;

export const useCmSettings = () =>
  useQuery({
    queryKey: cmSettingsKey,
    queryFn: () => request<CmSettings>('/api/kagami/cm-settings'),
  });

export const useUpdateCmSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (settings: CmSettings) =>
      request<CmSettings>('/api/kagami/cm-settings', json('PUT', settings)),
    onSuccess: (data) => client.setQueryData(cmSettingsKey, data),
  });
};
