import { useQuery } from '@tanstack/react-query';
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

/** Mirakurun のチューナーの数と空き */
export const useTuners = () =>
  useQuery({
    queryKey: ['tuners'],
    staleTime: 60 * 1000,
    queryFn: async () => {
      const response = await fetch('/api/play/tuners');
      if (!response.ok) throw new Error(`transcoder: ${response.status}`);
      return (await response.json()) as { total: number; free: number };
    },
  });
