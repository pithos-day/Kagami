import { t } from '../../i18n/index.ts';
import {
  patternLetter,
  THUMBNAIL_PATTERNS,
  thumbnailPatternSetting,
  useThumbnailPattern,
} from './thumbnailPattern.ts';

// 録画一覧・クリップ・ゴミ箱の切り替え（RecordedTabs）と同じ見た目にする（button の枠と背景は消す）
const tab =
  'min-w-8 rounded-md border-0 px-2 py-1 text-sm font-medium transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';
const inactive = 'bg-transparent text-muted-foreground';

/**
 * 録画の一覧のサムネイルの選び方（A, B, C...）の切り替え。試験的な機能を出していなければ何も出さない。
 * それぞれの選び方の説明は、ボタンに合わせたときに出す
 */
export const ThumbnailPatternSwitch = () => {
  const current = useThumbnailPattern();
  if (current === undefined) return null;
  return (
    <fieldset
      aria-label={t('recorded.thumbnailPattern')}
      title={t('recorded.thumbnailPattern')}
      className="m-0 mb-4 inline-flex min-w-0 gap-1 rounded-lg border-0 bg-muted p-1"
    >
      {THUMBNAIL_PATTERNS.map((pattern) => {
        const label = t(`recorded.thumbnailPattern.${pattern}`);
        return (
          <button
            key={pattern}
            type="button"
            aria-pressed={pattern === current}
            aria-label={`${patternLetter(pattern)}: ${label}`}
            title={`${patternLetter(pattern)}: ${label}`}
            className={`${tab} ${pattern === current ? active : inactive}`}
            onClick={() => thumbnailPatternSetting.set(pattern)}
          >
            {patternLetter(pattern)}
          </button>
        );
      })}
    </fieldset>
  );
};
