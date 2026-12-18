import type { ReceptionWarning } from '../../api/kagami/liveThumbnails.ts';
import { t } from '../../i18n/index.ts';

/**
 * 受信が悪いチャンネルの印に付ける説明。一覧はだれでも見るので、チューナーの名前や C/N は出さない
 * （どのチューナーで測ったかは、管理者がアンテナ設定の表で見る）
 */
export const receptionLabel = (warning: ReceptionWarning): string => {
  if (warning.reason === 'failed') return t('reception.failed');
  return t(warning.level === 'bad' ? 'reception.cn.bad' : 'reception.cn.weak');
};
