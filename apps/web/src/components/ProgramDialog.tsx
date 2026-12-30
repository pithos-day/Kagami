import { useEffect, useRef } from 'react';
import { Link } from 'react-router';
import type { Program } from '../api/epgstation/client.ts';
import { useAddReserve } from '../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../api/kagami/owners.ts';
import { reserveBlockedReason, useStorageStatus } from '../api/kagami/storage.ts';
import { useCurrentUser } from '../features/auth/currentUser.ts';
import type { ReserveMark } from '../features/guide/reserveState.ts';
import {
  ReserveActionButton,
  useReserveActions,
} from '../features/reserves/ReserveActionButton.tsx';
import { ReserveConflicts } from '../features/reserves/ReserveConflicts.tsx';
import { useReserveConflicts } from '../features/reserves/useReserveConflicts.ts';
import { t } from '../i18n/index.ts';
import { useBranding } from '../lib/branding.ts';
import { ruleKeyword } from '../lib/programName.ts';
import { reserveAction } from '../lib/reserveAction.ts';
import { formatRange } from '../lib/time.ts';
import { PersonLabel } from './PersonLabel.tsx';
import { RawSaveSection } from './RawSaveSection.tsx';

type Props = {
  program: Program;
  channelName: string;
  /** 予約済み（除外も含む）なら予約の状態 */
  mark: ReserveMark | undefined;
  onClose: () => void;
};

export const ProgramDialog = ({ program, channelName, mark, onClose }: Props) => {
  const ref = useRef<HTMLDialogElement>(null);
  const user = useCurrentUser();
  const isAdmin = user.role === 'admin';
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const branding = useBranding();
  const owner = mark
    ? reserveOwner(owners.data, { id: mark.reserveId, ruleId: mark.ruleId })
    : undefined;
  const addReserve = useAddReserve();
  const actions = useReserveActions();
  const pending = addReserve.isPending || actions.pending;
  const error = addReserve.error ?? actions.error;
  // 予約済みなら、取り消す・除外する・解除するのどれか（できる人にだけ出す）
  const action =
    mark &&
    reserveAction(
      { ruleId: mark.ruleId, isSkip: mark.state === 'skip', isOverlap: mark.state === 'overlap' },
      user,
      owner,
    );
  const now = Date.now();
  const isPast = program.endAt <= now;
  const isOnAir = program.startAt <= now && !isPast;
  const canReserve = mark === undefined && !isPast;
  const conflicts = useReserveConflicts(canReserve ? program : undefined);
  const storage = useStorageStatus();
  const blocked = canReserve ? reserveBlockedReason(storage.data) : undefined;

  useEffect(() => {
    ref.current?.showModal();
  }, []);

  return (
    <dialog ref={ref} className="program-dialog" onClose={onClose}>
      <header>
        <p className="program-dialog-meta">
          {channelName}　{formatRange(program.startAt, program.endAt)}
        </p>
        <h2>{program.name}</h2>
      </header>
      <div className="program-dialog-body">
        {mark && mark.state !== 'skip' && (
          <p className="program-dialog-meta flex items-center">
            {mark.ruleId !== undefined ? t('program.reservedByRule') : t('program.reserved')}
            <PersonLabel
              userId={owner}
              unknownLabel={
                branding.name
                  ? t('program.owner.outside', { name: branding.name })
                  : t('person.unknown')
              }
              pending={ownersPending}
            />
          </p>
        )}
        {program.description && <p>{program.description}</p>}
        {program.extended && <pre className="program-dialog-extended">{program.extended}</pre>}
        {isPast && <RawSaveSection program={program} />}
      </div>
      {isPast && mark === undefined && <p className="muted">{t('program.ended')}</p>}
      {blocked && <p className="error">{blocked}</p>}
      <ReserveConflicts conflicts={conflicts} />
      {error && <p className="error">{error.message}</p>}
      <footer className="program-dialog-actions">
        {isOnAir && (
          <Link to={`/live/${program.channelId}`} className="button primary">
            {t('program.watch')}
          </Link>
        )}
        {mark === undefined && (
          <button
            type="button"
            className="primary"
            disabled={pending || isPast || conflicts.length > 0 || blocked !== undefined}
            onClick={() => addReserve.mutate({ programId: program.id })}
          >
            {t('program.reserve')}
          </button>
        )}
        {mark && action && (
          <ReserveActionButton
            action={action}
            disabled={pending}
            onClick={() => actions.run(action, mark.reserveId)}
          />
        )}
        {isAdmin && (
          <Link
            to={`/reserves/rules/new?keyword=${encodeURIComponent(ruleKeyword(program.name))}`}
            className="button"
          >
            {t('program.createRule')}
          </Link>
        )}
        <button type="button" onClick={() => ref.current?.close()}>
          {t('common.close')}
        </button>
      </footer>
    </dialog>
  );
};
