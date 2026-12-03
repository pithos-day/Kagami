import { useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router';
import { useReserveLists, useSchedules } from '../../api/epgstation/queries.ts';
import { ProgramDialog } from '../../components/ProgramDialog.tsx';
import {
  addDays,
  DAY_LENGTH_MS,
  formatDate,
  formatTime,
  GUIDE_DAY_START_HOUR,
  guideDayStart,
} from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { nowOffset, PX_PER_MINUTE, programBlock } from './layout.ts';
import { reserveMarksByProgram } from './reserveState.ts';

const DAYS_AHEAD = 8;
const HOURS = Array.from({ length: 24 }, (_, i) => (GUIDE_DAY_START_HOUR + i) % 24);

export const GuidePage = () => {
  const now = useNow();
  const today = guideDayStart(now);
  const [dayStart, setDayStart] = useState(today);
  const dayEnd = dayStart + DAY_LENGTH_MS;
  const [selected, setSelected] = useState<{ programId: number; channelName: string }>();

  const schedules = useSchedules(dayStart, dayEnd);
  const reserveLists = useReserveLists(dayStart, dayEnd);
  const marks = useMemo(() => reserveMarksByProgram(reserveLists.data), [reserveLists.data]);

  const nowTop = nowOffset(now, dayStart, dayEnd);
  const scrollRef = useRef<HTMLDivElement>(null);
  const hasSchedules = schedules.data !== undefined;

  // 今日を開いたときは現在時刻の少し上までスクロールする。日付を切り替えたら先頭に戻す
  // biome-ignore lint/correctness/useExhaustiveDependencies: 日付の切り替えと初回描画のときだけ動かす
  useEffect(() => {
    if (!scrollRef.current || !hasSchedules) return;
    scrollRef.current.scrollTop = dayStart === today && nowTop !== null ? nowTop - 60 : 0;
  }, [dayStart, hasSchedules]);

  const selectedProgram = selected
    ? schedules.data
        ?.flatMap((schedule) => schedule.programs)
        .find((program) => program.id === selected.programId)
    : undefined;

  return (
    <div className="guide">
      <div className="guide-days" role="tablist">
        {Array.from({ length: DAYS_AHEAD }, (_, i) => addDays(today, i)).map((day) => (
          <button
            key={day}
            type="button"
            role="tab"
            aria-selected={day === dayStart}
            onClick={() => setDayStart(day)}
          >
            {formatDate(day)}
          </button>
        ))}
      </div>

      {schedules.error && <p className="error">{schedules.error.message}</p>}
      {schedules.isPending && <p className="muted">読み込み中…</p>}

      {schedules.data && (
        <div className="guide-scroll" ref={scrollRef}>
          <div
            className="guide-grid"
            style={{
              gridTemplateColumns: `3rem repeat(${schedules.data.length}, minmax(10rem, 1fr))`,
            }}
          >
            <div className="guide-corner" />
            {schedules.data.map(({ channel }) => (
              <Link
                key={channel.id}
                to={`/live/${channel.id}`}
                className="guide-channel"
                title="ライブで見る"
              >
                {channel.name}
              </Link>
            ))}

            <div className="guide-hours">
              {HOURS.map((hour) => (
                <div key={hour} className="guide-hour" style={{ height: 60 * PX_PER_MINUTE }}>
                  {hour}
                </div>
              ))}
            </div>

            {schedules.data.map(({ channel, programs }) => (
              <div
                key={channel.id}
                className="guide-column"
                style={{ height: 24 * 60 * PX_PER_MINUTE }}
              >
                {programs.map((program) => {
                  const block = programBlock(program, dayStart, dayEnd);
                  if (!block) return null;
                  const mark = marks.get(program.id);
                  return (
                    <button
                      key={program.id}
                      type="button"
                      className="guide-program"
                      data-reserve={mark?.state}
                      data-genre={program.genre1}
                      data-past={program.endAt <= now || undefined}
                      style={{ top: block.top, height: block.height }}
                      onClick={() =>
                        setSelected({ programId: program.id, channelName: channel.name })
                      }
                    >
                      <span className="guide-program-time">{formatTime(program.startAt)}</span>
                      <span className="guide-program-name">{program.name}</span>
                    </button>
                  );
                })}
              </div>
            ))}

            {nowTop !== null && (
              <div
                className="guide-now"
                style={{ top: `calc(var(--guide-header) + ${nowTop}px)` }}
              />
            )}
          </div>
        </div>
      )}

      {selected && selectedProgram && (
        <ProgramDialog
          program={selectedProgram}
          channelName={selected.channelName}
          mark={marks.get(selectedProgram.id)}
          onClose={() => setSelected(undefined)}
        />
      )}
    </div>
  );
};
