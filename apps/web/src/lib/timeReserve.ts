import { t } from '../i18n/index.ts';
import { DAY_MS, MINUTE_MS } from './time.ts';

/**
 * 時刻を指定した予約の入力。番組表にない放送や、番組の前後も続けて録りたいときに使う。
 * 日付と時刻は日本時間（<input type="date"> と <input type="time"> の値の形）
 */
export type TimeReserveForm = {
  channelId: number | undefined;
  /** 2026-12-30 の形 */
  date: string;
  /** 21:00 の形。終わりが始まり以前なら、翌日の時刻とみなす */
  start: string;
  end: string;
  name: string;
};

/** server（reserves.go）と同じ */
export const TIME_RESERVE_NAME_MAX = 200;

const DEFAULT_LENGTH_MS = 30 * MINUTE_MS;
const JST_OFFSET_MS = 9 * 60 * MINUTE_MS;

const jst = (ms: number) => new Date(ms + JST_OFFSET_MS).toISOString();
const dateValue = (ms: number) => jst(ms).slice(0, 10);
const timeValue = (ms: number) => jst(ms).slice(11, 16);

/** 開いたときの値。次の 5 分ちょうどから 30 分間 */
export const emptyTimeReserve = (now: number, channelId: number | undefined): TimeReserveForm => {
  const startAt = Math.ceil(now / (5 * MINUTE_MS)) * 5 * MINUTE_MS;
  return {
    channelId,
    date: dateValue(startAt),
    start: timeValue(startAt),
    end: timeValue(startAt + DEFAULT_LENGTH_MS),
    name: '',
  };
};

/** 入力した時刻の範囲。日付か時刻が入っていないか、始まりと終わりが同じなら undefined */
export const timeReserveSpan = (
  form: Pick<TimeReserveForm, 'date' | 'start' | 'end'>,
): { startAt: number; endAt: number } | undefined => {
  const at = (time: string) => Date.parse(`${form.date}T${time}:00+09:00`);
  const startAt = at(form.start);
  const endAt = at(form.end);
  if (Number.isNaN(startAt) || Number.isNaN(endAt) || startAt === endAt) return undefined;
  return { startAt, endAt: endAt < startAt ? endAt + DAY_MS : endAt };
};

/** 終わりが翌日になるか（画面で知らせる） */
export const endsNextDay = (form: Pick<TimeReserveForm, 'start' | 'end'>) =>
  form.start !== '' && form.end !== '' && form.end < form.start;

type Reserve = { ruleId?: number; channelId: number; startAt: number; endAt: number };

/**
 * 予約できない理由。予約できるなら undefined。
 * チューナーと録画の容量は、番組の予約と同じ判定を別に行う
 */
export const timeReserveProblem = (
  form: TimeReserveForm,
  now: number,
  reserves: readonly Reserve[] | undefined,
): string | undefined => {
  if (form.channelId === undefined) return t('timeReserve.problem.channel');
  const span = timeReserveSpan(form);
  if (!span) return t('timeReserve.problem.time');
  if (span.endAt <= now) return t('timeReserve.problem.past');
  const name = form.name.trim();
  if (name === '') return t('timeReserve.problem.name');
  if ([...name].length > TIME_RESERVE_NAME_MAX) {
    return t('timeReserve.problem.nameLong', { max: TIME_RESERVE_NAME_MAX });
  }
  // EPGStation は、チャンネルと時刻が同じ手動の予約があると断る
  const taken = reserves?.some(
    (r) =>
      r.ruleId === undefined &&
      r.channelId === form.channelId &&
      r.startAt === span.startAt &&
      r.endAt === span.endAt,
  );
  return taken ? t('timeReserve.problem.taken') : undefined;
};
