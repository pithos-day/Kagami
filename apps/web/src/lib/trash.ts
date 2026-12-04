const HOUR_MS = 60 * 60 * 1000;
const DAY_MS = 24 * HOUR_MS;

/** ゴミ箱の録画が自動で削除されるまでの残り（「あと 3 日」など）。切り上げて、少なめには見せない */
export const formatPurgeRemaining = (purgeAt: number, now: number): string => {
  const left = purgeAt - now;
  if (left <= 0) return 'まもなく削除';
  if (left >= DAY_MS) return `あと ${Math.ceil(left / DAY_MS)} 日で削除`;
  return `あと ${Math.ceil(left / HOUR_MS)} 時間で削除`;
};
