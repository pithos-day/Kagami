import { useEffect, useRef } from 'react';
import { Link } from 'react-router';
import type { Program } from '../api/epgstation/client.ts';
import {
  useAddReserve,
  useChannels,
  useDeleteReserve,
  useReserves,
  useUnskipReserve,
} from '../api/epgstation/queries.ts';
import { reserveOwner, useOwners, useOwnersPending } from '../api/kagami/owners.ts';
import { reserveBlockedReason, useStorageStatus } from '../api/kagami/storage.ts';
import { useIsAdmin } from '../features/auth/currentUser.ts';
import type { ReserveMark } from '../features/guide/reserveState.ts';
import { useTuners } from '../features/player/backend.ts';
import { useBranding } from '../lib/branding.ts';
import { ruleKeyword } from '../lib/programName.ts';
import { conflictingReserves } from '../lib/reserveConflict.ts';
import { formatRange } from '../lib/time.ts';
import { PersonLabel } from './PersonLabel.tsx';

type Props = {
  program: Program;
  channelName: string;
  /** 予約済み（除外も含む）なら予約の状態 */
  mark: ReserveMark | undefined;
  onClose: () => void;
};

export const ProgramDialog = ({ program, channelName, mark, onClose }: Props) => {
  const ref = useRef<HTMLDialogElement>(null);
  const isAdmin = useIsAdmin();
  const owners = useOwners();
  const ownersPending = useOwnersPending();
  const branding = useBranding();
  const owner = mark
    ? reserveOwner(owners.data, { id: mark.reserveId, ruleId: mark.ruleId })
    : undefined;
  const addReserve = useAddReserve();
  const deleteReserve = useDeleteReserve();
  const unskipReserve = useUnskipReserve();
  const pending = addReserve.isPending || deleteReserve.isPending || unskipReserve.isPending;
  const error = addReserve.error ?? deleteReserve.error ?? unskipReserve.error;
  const now = Date.now();
  const isPast = program.endAt <= now;
  const isOnAir = program.startAt <= now && !isPast;
  const conflicts = useConflicts(program, mark === undefined && !isPast);
  const storage = useStorageStatus();
  const blocked = mark === undefined && !isPast ? reserveBlockedReason(storage.data) : undefined;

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
      {mark && mark.state !== 'skip' && (
        <p className="program-dialog-meta flex items-center">
          {mark.ruleId !== undefined ? 'ルールで予約' : '予約'}：
          <PersonLabel
            userId={owner}
            unknownLabel={branding.name ? `不明（${branding.name} 以外で予約）` : '不明'}
            pending={ownersPending}
          />
        </p>
      )}
      {program.description && <p>{program.description}</p>}
      {program.extended && <pre className="program-dialog-extended">{program.extended}</pre>}
      {blocked && <p className="error">{blocked}</p>}
      {conflicts.length > 0 && (
        <p className="error">
          同じ時間に「{conflicts.map((r) => r.name).join('」「')}
          」を録画するので、チューナーが足りず予約できません。
        </p>
      )}
      {error && <p className="error">{error.message}</p>}
      <footer className="program-dialog-actions">
        {isOnAir && (
          <Link to={`/live/${program.channelId}`} className="button primary">
            視聴する
          </Link>
        )}
        {mark === undefined ? (
          <button
            type="button"
            className="primary"
            disabled={pending || isPast || conflicts.length > 0 || blocked !== undefined}
            onClick={() => addReserve.mutate(program.id)}
          >
            予約する
          </button>
        ) : !isAdmin ? null : mark.state === 'skip' ? (
          <button
            type="button"
            disabled={pending}
            onClick={() => unskipReserve.mutate(mark.reserveId)}
          >
            除外を解除
          </button>
        ) : (
          <button
            type="button"
            className="danger"
            disabled={pending}
            onClick={() => deleteReserve.mutate(mark.reserveId)}
          >
            {mark.ruleId !== undefined ? 'ルールの予約から除外する' : '予約を取り消す'}
          </button>
        )}
        {isAdmin && (
          <Link
            to={`/reserves/rules/new?keyword=${encodeURIComponent(ruleKeyword(program.name))}`}
            className="button"
          >
            この番組名でルールを作る
          </Link>
        )}
        <button type="button" onClick={() => ref.current?.close()}>
          閉じる
        </button>
      </footer>
    </dialog>
  );
};

/** 予約するとチューナーが足りなくなるなら、その時間に録画する予約。分からないうちは空（サーバーに任せる） */
const useConflicts = (program: Program, enabled: boolean) => {
  const reserves = useReserves();
  const channels = useChannels();
  const tuners = useTuners();
  if (!enabled || !reserves.data || !channels.data || !tuners.data) return [];
  const physical = new Map(channels.data.map((c) => [c.id, `${c.channelType}:${c.channel}`]));
  return conflictingReserves(
    program,
    reserves.data.reserves,
    (id) => physical.get(id),
    tuners.data.total,
  );
};
