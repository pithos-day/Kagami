import { t } from '../../i18n/index.ts';
import type { Level } from '../player/SignalBars.tsx';

/**
 * C/N（dB）からアンテナの本数と色を決める。地デジの 64QAM は 19 dB 前後を下回ると誤りが出始める
 * （GV-M2TV で、19.4 dB のチャンネルは誤りなし、16〜18 dB のチャンネルは TEI が出続けた）
 */
export const cnLevel = (cn: number): Level => {
  const value = cn.toFixed(1);
  if (cn >= 22) return { bars: 4, tone: 'good', label: t('antenna.cn.good', { value }) };
  if (cn >= 19) return { bars: 3, tone: 'good', label: t('antenna.cn.good', { value }) };
  if (cn >= 17) return { bars: 2, tone: 'warn', label: t('antenna.cn.fair', { value }) };
  if (cn >= 15) return { bars: 1, tone: 'bad', label: t('antenna.cn.weak', { value }) };
  return { bars: 0, tone: 'bad', label: t('antenna.cn.poor', { value }) };
};
