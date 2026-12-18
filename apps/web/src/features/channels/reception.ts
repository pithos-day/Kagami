import type { ReceptionWarning } from '../../api/kagami/liveThumbnails.ts';
import { t } from '../../i18n/index.ts';

/**
 * 受信が悪いチャンネルの印に付ける説明。「受信が弱い（PX-Q3PE5-T1、C/N 15.2 dB）」のように、
 * どのチューナーで測ったかを添える（悪いのが局の電波なのか、そのチューナーなのかを見分けられるように）
 */
export const receptionLabel = (warning: ReceptionWarning): string => {
  const head =
    warning.reason === 'failed'
      ? t('reception.failed')
      : t(warning.level === 'bad' ? 'reception.cn.bad' : 'reception.cn.weak');
  const details = [
    ...(warning.tuner ? [warning.tuner] : []),
    ...(warning.cn === undefined ? [] : [t('reception.cn', { cn: warning.cn.toFixed(1) })]),
  ];
  return details.length > 0 ? `${head}（${details.join('、')}）` : head;
};
