import { LetterSwitch } from '../../components/LetterSwitch.tsx';
import { t } from '../../i18n/index.ts';
import { CM_LOGICS } from '../../lib/cmDetect.ts';
import { type CmMarks, cmLogicSetting } from './cmMarks.ts';

/**
 * CM の見分け方（A, B, C...）の切り替え（試験的な機能）。選んだ見分け方の CM の区間は再生バーに黄色で出す。
 * marks がなければ（試験的な機能を出していなければ）何も出さない
 */
export const CmLogicSwitch = ({ marks }: { marks: CmMarks | undefined }) => {
  if (!marks) return null;
  return (
    <div className="mb-3 flex justify-end">
      <LetterSwitch
        label={t('cm.logic')}
        options={CM_LOGICS}
        value={marks.logic}
        onChange={cmLogicSetting.set}
        describe={(logic) => t(`cm.logic.${logic}`)}
        note={marks.note}
        className="flex-row-reverse"
      />
    </div>
  );
};
