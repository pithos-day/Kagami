import { useMemo } from 'react';
import { useChannels, useDeleteReserve, useReserves } from '../../api/epgstation/queries.ts';
import { formatRange } from '../../lib/time.ts';

export const ReservesPage = () => {
  const reserves = useReserves();
  const channels = useChannels();
  const deleteReserve = useDeleteReserve();

  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  if (reserves.error) return <p className="error">{reserves.error.message}</p>;
  if (reserves.isPending) return <p className="muted">読み込み中…</p>;

  const items = [...reserves.data.reserves].sort((a, b) => a.startAt - b.startAt);

  return (
    <section className="reserves">
      <h1>予約 {reserves.data.total} 件</h1>
      {deleteReserve.error && <p className="error">{deleteReserve.error.message}</p>}
      {items.length === 0 ? (
        <p className="muted">予約はありません。番組表から番組を選んで予約できます。</p>
      ) : (
        <ul className="reserve-list">
          {items.map((reserve) => (
            <li key={reserve.id} className="reserve-item">
              <div>
                <p className="reserve-meta">
                  {formatRange(reserve.startAt, reserve.endAt)}　
                  {channelNames.get(reserve.channelId) ?? reserve.channelId}
                  {reserve.ruleId !== undefined && <span className="badge">ルール</span>}
                  {reserve.isConflict && <span className="badge badge-danger">競合</span>}
                  {reserve.isOverlap && <span className="badge">重複</span>}
                  {reserve.isSkip && <span className="badge">除外</span>}
                </p>
                <p className="reserve-name">{reserve.name}</p>
              </div>
              <button
                type="button"
                className="danger"
                disabled={deleteReserve.isPending}
                onClick={() => deleteReserve.mutate(reserve.id)}
              >
                取り消す
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
};
