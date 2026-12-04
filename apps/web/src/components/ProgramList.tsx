import { useMemo, useState } from 'react';
import type { Program } from '../api/epgstation/client.ts';
import { useChannels, useReserveLists } from '../api/epgstation/queries.ts';
import { reserveMarksByProgram } from '../features/guide/reserveState.ts';
import { formatRange } from '../lib/time.ts';
import { ProgramDialog } from './ProgramDialog.tsx';

const RESERVE_LABEL = {
  normal: '予約済み',
  conflict: '競合',
  skip: '除外',
  overlap: '重複',
} as const;

/** 番組の一覧。クリックで詳細を開き、そこから予約できる */
export const ProgramList = ({ programs }: { programs: Program[] }) => {
  const channels = useChannels();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  const startAt = Math.min(...programs.map((p) => p.startAt));
  const endAt = Math.max(...programs.map((p) => p.endAt));
  const reserveLists = useReserveLists(startAt, endAt);
  const marks = useMemo(() => reserveMarksByProgram(reserveLists.data), [reserveLists.data]);

  const [selectedId, setSelectedId] = useState<number>();
  const selected = programs.find((p) => p.id === selectedId);

  return (
    <>
      <ul className="list">
        {programs.map((program) => {
          const mark = marks.get(program.id);
          return (
            <li key={program.id}>
              <button
                type="button"
                className="list-item list-item-button"
                onClick={() => setSelectedId(program.id)}
              >
                <p className="list-meta">
                  {formatRange(program.startAt, program.endAt)}
                  {'　'}
                  {channelNames.get(program.channelId) ?? program.channelId}
                  {mark && (
                    <span
                      className={
                        mark.state === 'conflict' ? 'badge badge-danger' : 'badge badge-reserved'
                      }
                    >
                      {RESERVE_LABEL[mark.state]}
                    </span>
                  )}
                </p>
                <p className="list-title">{program.name}</p>
              </button>
            </li>
          );
        })}
      </ul>
      {selected && (
        <ProgramDialog
          program={selected}
          channelName={channelNames.get(selected.channelId) ?? ''}
          mark={marks.get(selected.id)}
          onClose={() => setSelectedId(undefined)}
        />
      )}
    </>
  );
};
