import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { RawRange } from '../../lib/rawCoverage.ts';
import { json, request } from './request.ts';

/** 視聴したときに受信した TS の残り具合（server の rawCoverageView） */
export type RawCoverage = {
  /** 終わった番組をこの TS から保存できるか */
  enabled: boolean;
  /** TS を残す時間 */
  keepMs: number;
  /** チャンネル ID → 残っている区間（時刻の順） */
  channels: Record<string, RawRange[]>;
  /** 保存している途中の番組の ID */
  saving: number[];
};

const rawCoverageKey = ['rawts'] as const;

/** 残っている区間は古いものから消えていくので、開いている間は取り直す */
export const useRawCoverage = (enabled = true) =>
  useQuery({
    queryKey: rawCoverageKey,
    queryFn: () => request<RawCoverage>('/api/kagami/rawts'),
    enabled,
    refetchInterval: 60 * 1000,
  });

/** 終わった番組を、視聴したときの TS から録画として保存する */
export const useSaveFromRawTS = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ programId, allowGaps }: { programId: number; allowGaps: boolean }) =>
      request<{ recordedId: number }>(
        '/api/kagami/rawts/save',
        json('POST', { programId, allowGaps }),
      ),
    onSettled: () => client.invalidateQueries({ queryKey: rawCoverageKey }),
  });
};
