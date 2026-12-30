/**
 * EPGStation への API が失敗したときに画面に出すメッセージ。
 * 間にいる Kagami の server（権限の確認など）は error、EPGStation は message で理由を返すので、
 * EPGStation から来たものにだけ「EPGStation:」を付けて出どころを見分けられるようにする
 */

import { t } from '../../i18n/index.ts';
export const epgErrorMessage = (error: unknown, response: Response): string => {
  const body = typeof error === 'object' && error !== null ? error : {};
  if ('error' in body) return String(body.error);
  if (response.status === 403) return t('error.adminOnly');
  if ('message' in body) return `EPGStation: ${String(body.message)}`;
  return `EPGStation: ${response.status} ${response.statusText}`;
};
