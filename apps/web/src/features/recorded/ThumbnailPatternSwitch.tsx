import { LetterSwitch } from '../../components/LetterSwitch.tsx';
import { t } from '../../i18n/index.ts';
import {
  THUMBNAIL_PATTERNS,
  thumbnailPatternSetting,
  useThumbnailPattern,
} from './thumbnailPattern.ts';

/**
 * 録画の一覧のサムネイルの選び方（A, B, C...）の切り替え。試験的な機能を出していなければ何も出さない
 */
export const ThumbnailPatternSwitch = () => {
  const current = useThumbnailPattern();
  if (current === undefined) return null;
  return (
    <LetterSwitch
      className="mb-4"
      label={t('recorded.thumbnailPattern')}
      options={THUMBNAIL_PATTERNS}
      value={current}
      onChange={thumbnailPatternSetting.set}
      describe={(pattern) => t(`recorded.thumbnailPattern.${pattern}`)}
    />
  );
};
