import { t } from '../../i18n/index.ts';
import type { LiveCmMarks } from './cmMarks.ts';

/**
 * ライブの CM の区間を見つけている状態（試験的な機能）。見つけた CM の区間は再生バーに黄色で出す。
 * marks がなければ（試験的な機能を出していない・CM の流れないチャンネル）何も出さない
 */
export const LiveCmNote = ({ marks }: { marks: LiveCmMarks | undefined }) => {
  if (!marks) return null;
  return (
    <p className="mb-3 text-right text-xs text-muted-foreground">
      {t('cm.live')}: {marks.note}
    </p>
  );
};
