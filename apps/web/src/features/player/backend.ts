import { useQuery } from '@tanstack/react-query';
import { useHlsModes } from '../../api/epgstation/queries.ts';
import { startEpgStationSession } from './epgstationSession.ts';
import type { StartSession } from './session.ts';
import { startTranscoderSession } from './transcoderSession.ts';

type Backend = 'transcoder' | 'epgstation';

const STORAGE_KEY = 'kagami.player';

/**
 * 再生に使うサーバー。通常は transcoder で、URL に ?player=epgstation を付けると EPGStation に切り替わる
 * （?player=transcoder で戻す）。選んだものはこのブラウザに覚えておく。
 */
const playbackBackend = (): Backend => {
  const param = new URLSearchParams(window.location.search).get('player');
  try {
    if (param === 'epgstation' || param === 'transcoder') localStorage.setItem(STORAGE_KEY, param);
    return localStorage.getItem(STORAGE_KEY) === 'epgstation' ? 'epgstation' : 'transcoder';
  } catch {
    return param === 'epgstation' ? 'epgstation' : 'transcoder';
  }
};

export const startSession: StartSession = (options) =>
  playbackBackend() === 'epgstation'
    ? startEpgStationSession(options)
    : startTranscoderSession(options);

type Qualities = { names: string[]; defaultName: string | undefined };

/** 選べる画質。transcoder は /api/play/qualities、EPGStation は設定の HLS の名前 */
export const useQualities = (kind: 'live' | 'recorded'): Qualities => {
  const backend = playbackBackend();
  const epgModes = useHlsModes(kind);
  const transcoder = useQuery({
    queryKey: ['transcoderQualities'],
    enabled: backend === 'transcoder',
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      const response = await fetch('/api/play/qualities');
      if (!response.ok) throw new Error(`transcoder: ${response.status}`);
      return (await response.json()) as { qualities: { name: string }[]; default: string };
    },
  });

  if (backend === 'epgstation') return { names: epgModes, defaultName: epgModes[0] };
  return {
    names: transcoder.data?.qualities.map((q) => q.name) ?? [],
    defaultName: transcoder.data?.default,
  };
};
