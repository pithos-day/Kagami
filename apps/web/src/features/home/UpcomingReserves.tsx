import { useMemo } from 'react';
import { Link } from 'react-router';
import { useChannels, useReserves } from '../../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../../api/kagami/owners.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { formatRange } from '../../lib/time.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';

/** トップに出す件数 */
const LIMIT = 8;

/** これからの予約（除外したものは出さない）。全部は予約のページで見る */
const UpcomingReserves = () => {
  const reserves = useReserves();
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const channels = useChannels();
  const channelById = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel])),
    [channels.data],
  );

  if (reserves.error) return <p className="error">{reserves.error.message}</p>;
  if (reserves.isPending) return <p className="muted">読み込み中…</p>;
  const items = reserves.data.reserves
    .filter((r) => !r.isSkip)
    .sort((a, b) => a.startAt - b.startAt)
    .slice(0, LIMIT);
  if (items.length === 0) return <p className="muted text-sm">予約はありません。</p>;

  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {items.map((reserve) => {
        const channel = channelById.get(reserve.channelId);
        return (
          <li key={reserve.id} className="flex items-start gap-3 rounded-lg p-2">
            {channel && (
              <ChannelLogo
                channelId={channel.id}
                name={channel.name}
                hasLogo={channel.hasLogoData}
                className="mt-0.5 h-7 w-12"
              />
            )}
            <div className="min-w-0 flex-1">
              <p className="m-0 text-xs text-muted-foreground">
                {formatRange(reserve.startAt, reserve.endAt)}
                {reserve.isConflict && <span className="badge badge-danger ml-1">競合</span>}
              </p>
              <p className="m-0 line-clamp-2 text-sm font-semibold leading-snug">{reserve.name}</p>
              <p className="m-0 mt-1 text-xs text-muted-foreground">
                <PersonLabel userId={reserveOwner(owners.data, reserve)} pending={ownersPending} />
              </p>
            </div>
          </li>
        );
      })}
    </ul>
  );
};

/** 見出しと「すべて見る」 */
export const UpcomingReservesSection = () => (
  <div>
    <div className="mb-2 flex items-baseline justify-between">
      <h2 className="text-lg font-bold">予約</h2>
      <Link to="/reserves" className="text-sm">
        すべて見る
      </Link>
    </div>
    <UpcomingReserves />
  </div>
);
