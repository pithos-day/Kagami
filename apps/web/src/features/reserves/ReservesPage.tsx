import { useState } from 'react';
import { Link } from 'react-router';
import { useChannelNames, useReserves } from '../../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../../api/kagami/owners.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { reserveAction } from '../../lib/reserveAction.ts';
import { formatRange } from '../../lib/time.ts';
import { useCurrentUser } from '../auth/currentUser.ts';
import { ReserveActionButton, useReserveActions } from './ReserveActionButton.tsx';
import { ReservesTabs } from './ReservesTabs.tsx';
import { TimeReserveDialog } from './TimeReserveDialog.tsx';

export const ReservesPage = () => {
  const reserves = useReserves();
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const user = useCurrentUser();
  const isAdmin = user.role === 'admin';
  const actions = useReserveActions();
  const [adding, setAdding] = useState(false);

  const channelNames = useChannelNames();

  if (reserves.error) return <p className="page error">{reserves.error.message}</p>;
  if (reserves.isPending) return <p className="page muted">{t('common.loading')}</p>;

  const items = [...reserves.data.reserves].sort((a, b) => a.startAt - b.startAt);

  return (
    <section className="page">
      <ReservesTabs />
      <div className="page-header">
        <h1>{t('reserves.title', { count: reserves.data.total })}</h1>
        <button type="button" className="primary" onClick={() => setAdding(true)}>
          {t('reserves.addTime')}
        </button>
      </div>
      {adding && <TimeReserveDialog onClose={() => setAdding(false)} />}
      {actions.error && <p className="error">{actions.error.message}</p>}
      {items.length === 0 ? (
        <p className="muted">{t('reserves.empty')}</p>
      ) : (
        <ul className="list">
          {items.map((reserve) => {
            const owner = reserveOwner(owners.data, reserve);
            const action = reserveAction(reserve, user, owner);
            return (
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
                    {reserve.isTimeSpecified && (
                      <span className="badge">{t('reserves.timeSpecified')}</span>
                    )}
                    {reserve.isConflict && (
                      <span className="badge badge-danger">{t('program.mark.conflict')}</span>
                    )}
                    {reserve.isOverlap && (
                      <span className="badge">{t('program.mark.overlap')}</span>
                    )}
                    {reserve.isSkip && <span className="badge">{t('program.mark.skip')}</span>}
                  </p>
                  <p className="list-title">{reserve.name}</p>
                  {/* アイコンが行の高さより大きいので、行ごと中央にそろえる（上下の行に被らないように） */}
                  <p className="list-meta mt-0.5 flex items-center">
                    {t(
                      reserve.ruleId !== undefined ? 'program.reservedByRule' : 'program.reserved',
                    )}
                    <PersonLabel userId={owner} pending={ownersPending} />
                  </p>
                </div>
                {action && (
                  <ReserveActionButton
                    action={action}
                    short
                    disabled={actions.pending}
                    onClick={() => actions.run(action, reserve.id)}
                  />
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
};
