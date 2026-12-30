import { locale, t } from '../i18n/index.ts';

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'] as const;

/** バイト数を 1000 単位で読みやすくする（容量の上限の入力も 1 GB = 1000^3 バイト） */
export const formatBytes = (bytes: number): string => {
  let value = bytes;
  let unit = 0;
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000;
    unit++;
  }
  return `${value >= 100 || unit === 0 ? Math.round(value) : value.toFixed(1)} ${UNITS[unit]}`;
};

const compactCountFormat = new Intl.NumberFormat(locale, {
  notation: 'compact',
  maximumFractionDigits: 1,
  // 切り捨てにして、実際より多く見せない（99,999 は「10万」ではなく「9.9万」）
  roundingMode: 'trunc',
  useGrouping: 'always',
});

/**
 * 件数を狭い所に収まるように表示する。単位は言語に従う（日本語は「9,999」「1.2万」、英語は「9.9K」）
 */
export const formatCompactCount = (count: number): string => compactCountFormat.format(count);

/** 長さ（ms）を「1時間30分」のように表示する */
export const formatDuration = (ms: number): string => {
  const minutes = Math.round(ms / 60000);
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  if (h === 0) return t('duration.minutes', { m });
  return m === 0 ? t('duration.hours', { h }) : t('duration.hoursMinutes', { h, m });
};

/** 秒を「1:02:03」「12:34」のように表示する（動画の長さの表示） */
export const formatClockDuration = (seconds: number): string => {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s % 60)}` : `${m}:${pad2(s % 60)}`;
};

/** 2 桁にゼロ埋めする（時刻の分・秒など） */
export const pad2 = (n: number) => String(n).padStart(2, '0');
