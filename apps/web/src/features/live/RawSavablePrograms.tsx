import { useState } from 'react';
import type { Program } from '../../api/epgstation/client.ts';
import { useRecentEndedPrograms } from '../../api/epgstation/queries.ts';
import { useRawCoverage } from '../../api/kagami/rawts.ts';
import { ProgramDialog } from '../../components/ProgramDialog.tsx';
import { t } from '../../i18n/index.ts';
import { programCoverage } from '../../lib/rawCoverage.ts';
import { formatRange } from '../../lib/time.ts';
import { TIMESHIFT_SPAN_MS } from '../player/timeline.ts';

/** 見ているチャンネルの、視聴したときの映像が残っている終わった番組。押すと番組詳細から保存できる */
export const RawSavablePrograms = ({
  channelId,
  channelName,
}: {
  channelId: number;
  channelName: string;
}) => {
  const raw = useRawCoverage();
  const programs = useRecentEndedPrograms(channelId, Date.now() - TIMESHIFT_SPAN_MS);
  const [selected, setSelected] = useState<Program>();
  if (!raw.data?.enabled) return null;
  const ranges = raw.data.channels[String(channelId)];
  const items = (programs.data ?? []).flatMap((program) => {
    const coverage = programCoverage(ranges, program.startAt, program.endAt, raw.data.keepMs);
    return coverage.saveable ? [{ program, coverage }] : [];
  });
  if (items.length === 0) return null;

  return (
    <section className="max-sm:px-4">
      <h2 className="mb-2 text-base font-bold">{t('live.rawSavable')}</h2>
      {/* 暗黙の auto 列だと長い番組名（truncate）の幅まで列が広がり、スマホで画面からはみ出す */}
      <ul className="grid grid-cols-[minmax(0,1fr)] gap-1">
        {items.map(({ program, coverage }) => (
          <li key={program.id}>
            <button
              type="button"
              className="flex w-full items-baseline gap-2 text-left"
              onClick={() => setSelected(program)}
            >
              <span className="shrink-0 text-sm text-muted-foreground">
                {formatRange(program.startAt, program.endAt)}
              </span>
              <span className="min-w-0 flex-1 truncate">{program.name}</span>
              <span className="shrink-0 text-sm text-muted-foreground">
                {t('live.rawSavable.percent', {
                  percent: String(Math.floor(coverage.ratio * 100)),
                })}
              </span>
            </button>
          </li>
        ))}
      </ul>
      {selected && (
        <ProgramDialog
          program={selected}
          channelName={channelName}
          mark={undefined}
          onClose={() => setSelected(undefined)}
        />
      )}
    </section>
  );
};
