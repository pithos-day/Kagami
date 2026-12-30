import { t } from '../i18n/index.ts';
import { DAY_MS, HOUR_MS } from './time.ts';

/** ゴミ箱の録画が自動で削除されるまでの残り（「あと 3 日」など）。切り上げて、少なめには見せない */
export const formatPurgeRemaining = (purgeAt: number, now: number): string => {
  const left = purgeAt - now;
  if (left <= 0) return t('trash.remaining.soon');
  if (left >= DAY_MS) return t('trash.remaining.days', { days: Math.ceil(left / DAY_MS) });
  return t('trash.remaining.hours', { hours: Math.ceil(left / HOUR_MS) });
};
