import { useMemo } from 'react';
import { Link } from 'react-router';
import {
  useChannels,
  useDeleteReserve,
  useReserves,
  useUnskipReserve,
} from '../../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../../api/kagami/owners.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { formatRange } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { ReservesTabs } from './ReservesTabs.tsx';

export const ReservesPage = () => {
  const reserves = useReserves();
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const isAdmin = useIsAdmin();
  const channels = useChannels();
  const deleteReserve = useDeleteReserve();
  const unskipReserve = useUnskipReserve();
  const pending = deleteReserve.isPending || unskipReserve.isPending;
  const mutationError = deleteReserve.error ?? unskipReserve.error;

  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  if (reserves.error) return <p className="page error">{reserves.error.message}</p>;
  if (reserves.isPending) return <p className="page muted">読み込み中…</p>;

  const items = [...reserves.data.reserves].sort((a, b) => a.startAt - b.startAt);

  return (
    <section className="page">
      <ReservesTabs />
      <div className="page-header">
        <h1>予約 {reserves.data.total} 件</h1>
      </div>
      {mutationError && <p className="error">{mutationError.message}</p>}
      {items.length === 0 ? (
        <p className="muted">予約はありません。番組表から番組を選んで予約できます。</p>
      ) : (
        <ul className="list">
          {items.map((reserve) => (
            <li key={reserve.id} className="list-row" data-disabled={reserve.isSkip || undefined}>
              <div>
                <p className="list-meta">
                  {formatRange(reserve.startAt, reserve.endAt)}
                  {'　'}
                  {channelNames.get(reserve.channelId) ?? reserve.channelId}
                  {reserve.ruleId !== undefined &&
                    (isAdmin ? (
                      <Link
                        to={`/reserves/rules/${reserve.ruleId}`}
                        className="badge text-inherit no-underline hover:bg-muted"
                        title="このルールを編集"
                      >
                        ルール
                      </Link>
                    ) : (
                      <span className="badge">ルール</span>
                    ))}
                  {reserve.isConflict && <span className="badge badge-danger">競合</span>}
                  {reserve.isOverlap && <span className="badge">重複</span>}
                  {reserve.isSkip && <span className="badge">除外</span>}
                </p>
                <p className="list-title">{reserve.name}</p>
                {/* アイコンが行の高さより大きいので、行ごと中央にそろえる（上下の行に被らないように） */}
                <p className="list-meta mt-0.5 flex items-center">
                  {reserve.ruleId !== undefined ? 'ルールで予約' : '予約'}：
                  <PersonLabel
                    userId={reserveOwner(owners.data, reserve)}
                    pending={ownersPending}
                  />
                </p>
              </div>
              {!isAdmin ? null : reserve.isSkip ? (
                <button
                  type="button"
                  disabled={pending}
                  onClick={() => unskipReserve.mutate(reserve.id)}
                >
                  除外を解除
                </button>
              ) : (
                <button
                  type="button"
                  className="danger"
                  disabled={pending}
                  title={
                    reserve.ruleId !== undefined
                      ? 'ルールが同じ番組を予約し直さないように除外します'
                      : undefined
                  }
                  onClick={() => deleteReserve.mutate(reserve.id)}
                >
                  {reserve.ruleId !== undefined ? '除外する' : '取り消す'}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
};
