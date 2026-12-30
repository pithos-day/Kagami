import { describe, expect, it } from 'vitest';
import { t } from '../i18n/index.ts';
import {
  emptyTimeReserve,
  endsNextDay,
  type TimeReserveForm,
  timeReserveProblem,
  timeReserveSpan,
} from './timeReserve.ts';

const at = (iso: string) => Date.parse(`${iso}:00+09:00`);
const form: TimeReserveForm = {
  channelId: 1,
  date: '2026-12-31',
  start: '21:00',
  end: '23:30',
  name: '野球',
};
const now = at('2026-12-31T12:00');

describe('emptyTimeReserve', () => {
  it('次の 5 分ちょうどから 30 分間を、日本時間で入れる', () => {
    expect(emptyTimeReserve(at('2026-12-31T23:41'), 3)).toEqual({
      channelId: 3,
      date: '2026-12-31',
      start: '23:45',
      end: '00:15',
      name: '',
    });
  });
});

describe('timeReserveSpan', () => {
  it('日本時間として読む', () => {
    expect(timeReserveSpan(form)).toEqual({
      startAt: at('2026-12-31T21:00'),
      endAt: at('2026-12-31T23:30'),
    });
  });

  it('終わりが始まりより前なら翌日にする', () => {
    const late = { ...form, end: '01:00' };
    expect(timeReserveSpan(late)?.endAt).toBe(at('2027-01-01T01:00'));
    expect(endsNextDay(late)).toBe(true);
    expect(endsNextDay(form)).toBe(false);
  });

  it('入っていない値があるか、始まりと終わりが同じなら undefined', () => {
    expect(timeReserveSpan({ ...form, date: '' })).toBeUndefined();
    expect(timeReserveSpan({ ...form, start: '' })).toBeUndefined();
    expect(timeReserveSpan({ ...form, end: '21:00' })).toBeUndefined();
  });
});

describe('timeReserveProblem', () => {
  const problem = (patch: Partial<TimeReserveForm>, at = now) =>
    timeReserveProblem({ ...form, ...patch }, at, []);

  it('そろっていれば予約できる。もう始まっている時刻でもよい', () => {
    expect(problem({})).toBeUndefined();
    expect(problem({}, at('2026-12-31T22:00'))).toBeUndefined();
  });

  it('足りないものと、過ぎた時刻を断る', () => {
    expect(problem({ channelId: undefined })).toBe(t('timeReserve.problem.channel'));
    expect(problem({ end: '' })).toBe(t('timeReserve.problem.time'));
    expect(problem({}, at('2026-12-31T23:30'))).toBe(t('timeReserve.problem.past'));
    expect(problem({ name: '  ' })).toBe(t('timeReserve.problem.name'));
    expect(problem({ name: 'あ'.repeat(200) })).toBeUndefined();
    expect(problem({ name: 'あ'.repeat(201) })).toBe(
      t('timeReserve.problem.nameLong', { max: 200 }),
    );
  });

  it('チャンネルと時刻が同じ手動の予約があれば断る（ルールの予約は別）', () => {
    const same = { channelId: 1, ...timeReserveSpan(form) } as {
      channelId: number;
      startAt: number;
      endAt: number;
    };
    expect(timeReserveProblem(form, now, [same])).toBe(t('timeReserve.problem.taken'));
    expect(timeReserveProblem(form, now, [{ ...same, ruleId: 2 }])).toBeUndefined();
    expect(timeReserveProblem(form, now, [{ ...same, channelId: 2 }])).toBeUndefined();
    // まだ取れていなければ、EPGStation に任せる
    expect(timeReserveProblem(form, now, undefined)).toBeUndefined();
  });
});
