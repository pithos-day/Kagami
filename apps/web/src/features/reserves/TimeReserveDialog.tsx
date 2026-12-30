import { useId, useState } from 'react';
import { useAddReserve, useChannels, useReserves } from '../../api/epgstation/queries.ts';
import { reserveBlockedReason, useStorageStatus } from '../../api/kagami/storage.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { t } from '../../i18n/index.ts';
import { formatDuration } from '../../lib/format.ts';
import {
  emptyTimeReserve,
  endsNextDay,
  type TimeReserveForm,
  timeReserveProblem,
  timeReserveSpan,
} from '../../lib/timeReserve.ts';
import { useNow } from '../../lib/useNow.ts';
import { useChannelFilter } from '../channels/useChannelFilter.ts';
import { ReserveConflicts } from './ReserveConflicts.tsx';
import { useReserveConflicts } from './useReserveConflicts.ts';

/** チャンネルと時刻を指定して予約する */
export const TimeReserveDialog = ({ onClose }: { onClose: () => void }) => {
  const id = useId();
  const channels = useChannels();
  const reserves = useReserves();
  const storage = useStorageStatus();
  const addReserve = useAddReserve();
  const now = useNow();
  const { isShown } = useChannelFilter();
  // テレビのチャンネルだけ（ワンセグ・データ放送は録れない）
  const choices = channels.data?.filter((c) => c.type === 1 && isShown(c.id)) ?? [];
  const [form, setForm] = useState<TimeReserveForm>(() => emptyTimeReserve(Date.now(), undefined));
  const update = (patch: Partial<TimeReserveForm>) => setForm((prev) => ({ ...prev, ...patch }));

  const span = timeReserveSpan(form);
  const problem = timeReserveProblem(form, now, reserves.data?.reserves);
  const blocked = reserveBlockedReason(storage.data);
  const conflicts = useReserveConflicts(
    span && form.channelId !== undefined ? { channelId: form.channelId, ...span } : undefined,
  );
  const disabled =
    problem !== undefined || blocked !== undefined || conflicts.length > 0 || addReserve.isPending;

  return (
    <ConfirmDialog
      title={t('timeReserve.title')}
      confirmLabel={t('program.reserve')}
      confirmDisabled={disabled}
      onCancel={onClose}
      onConfirm={() => {
        if (form.channelId === undefined || !span) return;
        addReserve.mutate(
          { timeSpecifiedOption: { name: form.name.trim(), channelId: form.channelId, ...span } },
          { onSuccess: onClose },
        );
      }}
    >
      <label className="field-label" htmlFor={`${id}-name`}>
        {t('timeReserve.name')}
        <input
          id={`${id}-name`}
          type="text"
          data-autofocus
          value={form.name}
          placeholder={t('timeReserve.name.placeholder')}
          onChange={(e) => update({ name: e.target.value })}
        />
      </label>
      <label className="field-label" htmlFor={`${id}-channel`}>
        {t('timeReserve.channel')}
        <select
          id={`${id}-channel`}
          value={form.channelId ?? ''}
          onChange={(e) =>
            update({ channelId: e.target.value === '' ? undefined : Number(e.target.value) })
          }
        >
          <option value="">{t('timeReserve.channel.none')}</option>
          {choices.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      </label>
      <div className="flex flex-wrap gap-3">
        <label className="field-label" htmlFor={`${id}-date`}>
          {t('timeReserve.date')}
          <input
            id={`${id}-date`}
            type="date"
            value={form.date}
            onChange={(e) => update({ date: e.target.value })}
          />
        </label>
        {/* 狭い画面で折り返すときも、始まりと終わりは同じ行にする */}
        <div className="flex gap-3">
          <label className="field-label" htmlFor={`${id}-start`}>
            {t('timeReserve.start')}
            <input
              id={`${id}-start`}
              type="time"
              value={form.start}
              onChange={(e) => update({ start: e.target.value })}
            />
          </label>
          <label className="field-label" htmlFor={`${id}-end`}>
            {t('timeReserve.end')}
            <input
              id={`${id}-end`}
              type="time"
              value={form.end}
              onChange={(e) => update({ end: e.target.value })}
            />
          </label>
        </div>
      </div>
      {span && (
        <p className="program-dialog-meta">
          {t(endsNextDay(form) ? 'timeReserve.length.nextDay' : 'timeReserve.length', {
            length: formatDuration(span.endAt - span.startAt),
          })}
        </p>
      )}
      <p className="program-dialog-meta">{t('timeReserve.note')}</p>
      {/* 足りない項目は、直すまで出しておく（予約するボタンが押せない理由） */}
      {blocked ? (
        <p className="error">{blocked}</p>
      ) : (
        problem && <p className="muted text-sm">{problem}</p>
      )}
      <ReserveConflicts conflicts={conflicts} />
      {addReserve.error && <p className="error">{addReserve.error.message}</p>}
    </ConfirmDialog>
  );
};
