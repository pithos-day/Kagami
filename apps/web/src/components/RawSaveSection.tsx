import { useState } from 'react';
import { Link } from 'react-router';
import type { Program } from '../api/epgstation/client.ts';
import { useRawCoverage, useSaveFromRawTS } from '../api/kagami/rawts.ts';
import { reserveBlockedReason, useStorageStatus } from '../api/kagami/storage.ts';
import { t } from '../i18n/index.ts';
import { formatDuration } from '../lib/format.ts';
import { programCoverage, rawSaveState } from '../lib/rawCoverage.ts';
import { formatTime, HOUR_MS } from '../lib/time.ts';

/**
 * 終わった番組を、視聴したときに受信した映像から録画として保存する（番組詳細の中）。
 * 残っている部分を帯で出し、途切れていれば確かめてから保存させる
 */
export const RawSaveSection = ({ program }: { program: Program }) => {
  const ended = program.endAt <= Date.now();
  const raw = useRawCoverage(ended);
  const storage = useStorageStatus();
  const save = useSaveFromRawTS();
  const [allowGaps, setAllowGaps] = useState(false);

  const coverage =
    raw.data &&
    programCoverage(
      raw.data.channels[String(program.channelId)],
      program.startAt,
      program.endAt,
      raw.data.keepMs,
    );
  const state = rawSaveState({
    enabled: raw.data?.enabled,
    ended,
    coverage,
    saving: raw.data?.saving.includes(program.id) ?? false,
    storageBlocked: reserveBlockedReason(storage.data) !== undefined,
  });

  if (save.data) {
    return (
      <section className="raw-save">
        <p>
          {t('rawts.started')}
          <Link to={`/recorded/${save.data.recordedId}`}>{t('rawts.open')}</Link>
        </p>
      </section>
    );
  }
  if (state.kind === 'hidden' || !coverage || !raw.data) return null;
  // 残っていない番組は、帯も理由も出さない（ほとんどの番組がそうなので、ダイアログを狭くしない）
  if (state.kind === 'blocked' && state.reason === 'none' && coverage.coveredMs === 0) {
    return (
      <p className="program-dialog-meta">
        {t('rawts.none', { hours: String(Math.round(raw.data.keepMs / HOUR_MS)) })}
      </p>
    );
  }

  return (
    <section className="raw-save">
      <h3>{t('rawts.title')}</h3>
      <CoverageBar segments={coverage.segments} />
      <p className="program-dialog-meta">
        {t('rawts.covered', {
          duration: formatDuration(coverage.coveredMs),
          percent: String(Math.floor(coverage.ratio * 100)),
        })}
        {coverage.expiresAt !== undefined &&
          t('rawts.expires', { time: formatTime(coverage.expiresAt) })}
      </p>
      {state.kind === 'blocked' && <p className="error">{t(`rawts.blocked.${state.reason}`)}</p>}
      {state.kind === 'ready' && state.confirmGaps && (
        <>
          <p className="error">{t('rawts.gapWarning')}</p>
          <label className="raw-save-confirm">
            <input
              type="checkbox"
              checked={allowGaps}
              onChange={(e) => setAllowGaps(e.target.checked)}
            />
            {t('rawts.confirmGaps')}
          </label>
        </>
      )}
      {save.error && <p className="error">{save.error.message}</p>}
      {state.kind === 'ready' && (
        <div className="program-dialog-actions">
          <button
            type="button"
            className="primary"
            disabled={save.isPending || (state.confirmGaps && !allowGaps)}
            onClick={() => save.mutate({ programId: program.id, allowGaps: state.confirmGaps })}
          >
            {t('rawts.save')}
          </button>
        </div>
      )}
    </section>
  );
};

/** 番組の長さの帯に、残っている部分を塗る */
const CoverageBar = ({ segments }: { segments: { from: number; to: number }[] }) => (
  <div className="raw-save-bar" role="img" aria-label={t('rawts.bar')}>
    {segments.map((s) => (
      <span key={s.from} style={{ left: `${s.from * 100}%`, width: `${(s.to - s.from) * 100}%` }} />
    ))}
  </div>
);
