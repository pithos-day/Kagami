import { Link } from 'react-router';
import {
  useChannelNames,
  useDeleteReserve,
  useReserves,
  useUnskipReserve,
} from '../../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../../api/kagami/owners.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { formatRange } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { ReservesTabs } from './ReservesTabs.tsx';

export const ReservesPage = () => {
  const reserves = useReserves();
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const isAdmin = useIsAdmin();
  const deleteReserve = useDeleteReserve();
  const unskipReserve = useUnskipReserve();
  const pending = deleteReserve.isPending || unskipReserve.isPending;
  const mutationError = deleteReserve.error ?? unskipReserve.error;

  const channelNames = useChannelNames();

  if (reserves.error) return <p className="page error">{reserves.error.message}</p>;
  if (reserves.isPending) return <p className="page muted">{t('common.loading')}</p>;

  const items = [...reserves.data.reserves].sort((a, b) => a.startAt - b.startAt);

  return (
    <section className="page">
      <ReservesTabs />
      <div className="page-header">
        <h1>{t('reserves.title', { count: reserves.data.total })}</h1>
      </div>
      {mutationError && <p className="error">{mutationError.message}</p>}
      {items.length === 0 ? (
        <p className="muted">{t('reserves.empty')}</p>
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
                        title={t('reserves.editRule')}
                      >
                        {t('reserves.rule')}
                      </Link>
                    ) : (
                      <span className="badge">{t('reserves.rule')}</span>
                    ))}
                  {reserve.isConflict && (
                    <span className="badge badge-danger">{t('program.mark.conflict')}</span>
                  )}
                  {reserve.isOverlap && <span className="badge">{t('program.mark.overlap')}</span>}
                  {reserve.isSkip && <span className="badge">{t('program.mark.skip')}</span>}
                </p>
                <p className="list-title">{reserve.name}</p>
                {/* アイコンが行の高さより大きいので、行ごと中央にそろえる（上下の行に被らないように） */}
                <p className="list-meta mt-0.5 flex items-center">
                  {t(reserve.ruleId !== undefined ? 'program.reservedByRule' : 'program.reserved')}
                  <PersonLabel
                    userId={reserveOwner(owners.data, reserve)}
                    pending={ownersPending}
                  />
                </p>
              </div>
              {isAdmin &&
                (reserve.isSkip ? (
                  <button
                    type="button"
                    disabled={pending}
                    onClick={() => unskipReserve.mutate(reserve.id)}
                  >
                    {t('program.unskip')}
                  </button>
                ) : (
                  <button
                    type="button"
                    className="danger"
                    disabled={pending}
                    title={reserve.ruleId !== undefined ? t('reserves.skip.hint') : undefined}
                    onClick={() => deleteReserve.mutate(reserve.id)}
                  >
                    {reserve.ruleId !== undefined ? t('reserves.skip') : t('reserves.cancel')}
                  </button>
                ))}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
};
