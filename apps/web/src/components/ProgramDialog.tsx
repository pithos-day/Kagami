import { useEffect, useRef } from 'react';
import type { Program } from '../api/epgstation/client.ts';
import { useAddReserve, useDeleteReserve } from '../api/epgstation/queries.ts';
import { formatRange } from '../lib/time.ts';

type Props = {
  program: Program;
  channelName: string;
  /** 予約済みなら reserveId */
  reserveId: number | undefined;
  onClose: () => void;
};

export const ProgramDialog = ({ program, channelName, reserveId, onClose }: Props) => {
  const ref = useRef<HTMLDialogElement>(null);
  const addReserve = useAddReserve();
  const deleteReserve = useDeleteReserve();
  const pending = addReserve.isPending || deleteReserve.isPending;
  const error = addReserve.error ?? deleteReserve.error;
  const isPast = program.endAt <= Date.now();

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
      {program.description && <p>{program.description}</p>}
      {program.extended && <pre className="program-dialog-extended">{program.extended}</pre>}
      {error && <p className="error">{error.message}</p>}
      <footer className="program-dialog-actions">
        {reserveId === undefined ? (
          <button
            type="button"
            className="primary"
            disabled={pending || isPast}
            onClick={() => addReserve.mutate(program.id)}
          >
            予約する
          </button>
        ) : (
          <button
            type="button"
            className="danger"
            disabled={pending}
            onClick={() => deleteReserve.mutate(reserveId)}
          >
            予約を取り消す
          </button>
        )}
        <button type="button" onClick={() => ref.current?.close()}>
          閉じる
        </button>
      </footer>
    </dialog>
  );
};
