import type { MessageKey } from '../../i18n/index.ts';
import type { Wave } from '../../lib/channels.ts';

/** 放送波の名前 */
export const WAVE_LABEL: Record<Wave, MessageKey> = {
  GR: 'wave.gr',
  BS: 'wave.bs',
  CS: 'wave.cs',
  SKY: 'wave.sky',
};
