import { useChannels, useReserves } from '../../api/epgstation/queries.ts';
import { conflictingReserves } from '../../lib/reserveConflict.ts';
import { useTuners } from '../player/backend.ts';

type Span = { channelId: number; startAt: number; endAt: number };

/**
 * span を予約するとチューナーが足りなくなるなら、その時間に録画する予約。
 * 調べないとき（undefined）と、まだ分からないうちは空（サーバーに任せる）
 */
export const useReserveConflicts = (span: Span | undefined) => {
  const reserves = useReserves();
  const channels = useChannels();
  const tuners = useTuners();
  if (!span || !reserves.data || !channels.data || !tuners.data) return [];
  const tuning = new Map(
    channels.data.map((c) => [
      c.id,
      { physical: `${c.channelType}:${c.channel}`, type: c.channelType },
    ]),
  );
  return conflictingReserves(span, reserves.data.reserves, (id) => tuning.get(id), tuners.data);
};
