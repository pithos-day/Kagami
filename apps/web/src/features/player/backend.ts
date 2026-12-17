import { useQuery } from '@tanstack/react-query';
import { MINUTE_MS } from '../../lib/time.ts';
import type { TunerCounts } from '../../lib/tuners.ts';
import type { StartSession } from './session.ts';
import { startTranscoderSession } from './transcoderSession.ts';

export const startSession: StartSession = startTranscoderSession;

type Qualities = { names: string[]; defaultName: string | undefined };

/** transcoder で選べる画質（ライブと録画で共通） */
export const useQualities = (): Qualities => {
  const { data } = useQuery({
    queryKey: ['transcoderQualities'],
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      const response = await fetch('/api/play/qualities');
      if (!response.ok) throw new Error(`transcoder: ${response.status}`);
      return (await response.json()) as { qualities: { name: string }[]; default: string };
    },
  });
  return { names: data?.qualities.map((q) => q.name) ?? [], defaultName: data?.default };
};

/** Mirakurun のチューナーの数と空き（放送波ごとの数は groups）、受信しているチャンネル。refetchInterval を渡せば定期的に取り直す */
export const useTuners = (refetchInterval?: number) =>
  useQuery({
    queryKey: ['tuners'],
    staleTime: MINUTE_MS,
    refetchInterval,
    queryFn: async () => {
      const response = await fetch('/api/play/tuners');
      if (!response.ok) throw new Error(`transcoder: ${response.status}`);
      return (await response.json()) as TunerCounts & { channels: number[] };
    },
  });
