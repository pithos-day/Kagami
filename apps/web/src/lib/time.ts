/** EPGStation の時刻は UnixTime (ms)。表示は常に日本時間で行う */
const TIME_ZONE = 'Asia/Tokyo';

export const MINUTE_MS = 60 * 1000;
export const HOUR_MS = 60 * MINUTE_MS;
export const DAY_MS = 24 * HOUR_MS;

const JST_OFFSET_MS = 9 * HOUR_MS;

/** 番組表の 1 日の始まり（深夜番組を前日側に含める） */
export const GUIDE_DAY_START_HOUR = 4;
const GUIDE_DAY_START_MS = GUIDE_DAY_START_HOUR * HOUR_MS;

const timeFormat = new Intl.DateTimeFormat('ja-JP', {
  timeZone: TIME_ZONE,
  hour: '2-digit',
  minute: '2-digit',
});

const dateFormat = new Intl.DateTimeFormat('ja-JP', {
  timeZone: TIME_ZONE,
  month: 'numeric',
  day: 'numeric',
  weekday: 'short',
});

export const formatTime = (ms: number): string => timeFormat.format(ms);

export const formatDate = (ms: number): string => dateFormat.format(ms);

export const formatRange = (startAt: number, endAt: number): string =>
  `${formatDate(startAt)} ${formatTime(startAt)}〜${formatTime(endAt)}`;

/**
 * ms を含む番組表の 1 日の開始時刻を返す。
 * 日本時間には夏時間がないので、オフセットの足し引きだけで計算できる。
 */
export const guideDayStart = (ms: number): number => {
  const shifted = ms + JST_OFFSET_MS - GUIDE_DAY_START_MS;
  const dayIndex = Math.floor(shifted / DAY_MS);
  return dayIndex * DAY_MS - JST_OFFSET_MS + GUIDE_DAY_START_MS;
};

export const addDays = (ms: number, days: number): number => ms + days * DAY_MS;
