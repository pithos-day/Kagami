import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { RadioGroup, RadioGroupItem } from '../../components/ui/radio-group.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import { type ThemeSetting, useThemeSetting } from '../../lib/theme.ts';
import {
  DEFAULT_COMMENT_APPEARANCE,
  setCommentAppearance,
  useCommentAppearance,
} from '../jikkyo/commentStyle.ts';

const THEMES = [
  ['system', 'appearance.theme.system'],
  ['light', 'appearance.theme.light'],
  ['dark', 'appearance.theme.dark'],
] as const;

/** 外観設定。テーマ（ライト・ダーク）と実況コメントの見た目 */
export const AppearancePage = () => {
  const [theme, setTheme] = useThemeSetting();
  return (
    <section className="page">
      <div className="page-header">
        <h1>{t('appearance.title')}</h1>
      </div>
      <h2 className="text-base font-bold">{t('appearance.theme')}</h2>
      <p className="muted mb-3 text-sm">{t('appearance.theme.description')}</p>
      <RadioGroup
        value={theme}
        onValueChange={(value) => setTheme(value as ThemeSetting)}
        className="w-fit"
      >
        {THEMES.map(([value, key]) => (
          <div key={value} className="flex items-center gap-2">
            <RadioGroupItem
              value={value}
              id={`theme-${value}`}
              className="border-muted-foreground/50 bg-transparent p-0"
            />
            <Label htmlFor={`theme-${value}`}>{t(key)}</Label>
          </div>
        ))}
      </RadioGroup>

      <CommentSettings />
    </section>
  );
};

const percent = (n: number) => `${Math.round(n * 100)}%`;

const CommentSettings = () => {
  const { opacity, scale } = useCommentAppearance();
  return (
    <>
      <h2 className="text-base font-bold">{t('appearance.comments')}</h2>
      <p className="muted mb-3 text-sm">{t('appearance.comments.description')}</p>
      <div className="flex max-w-md flex-col gap-5">
        <SliderField
          id="comment-opacity"
          label={t('appearance.comments.opacity')}
          value={opacity}
          min={0.1}
          max={1}
          step={0.05}
          onChange={(value) => setCommentAppearance({ opacity: value })}
        />
        <SliderField
          id="comment-size"
          label={t('appearance.comments.size')}
          value={scale}
          min={0.5}
          max={2}
          step={0.1}
          onChange={(value) => setCommentAppearance({ scale: value })}
        />
        {/* 映像の上と同じように、暗い背景に縁取りの文字で見せる */}
        <div
          role="img"
          aria-label={t('appearance.comments.preview')}
          className="flex aspect-[16/5] items-center overflow-hidden rounded-lg bg-neutral-800 px-4"
        >
          <span
            className="jikkyo-comment static"
            style={{ opacity, fontSize: `${1.6 * scale}rem`, color: '#ffffff' }}
          >
            {t('appearance.comments.preview')}
          </span>
        </div>
        <Button
          variant="outline"
          className="w-fit"
          onClick={() =>
            // ずらす秒数はプレイヤーで合わせるものなので、ここでは戻さない
            setCommentAppearance({
              opacity: DEFAULT_COMMENT_APPEARANCE.opacity,
              scale: DEFAULT_COMMENT_APPEARANCE.scale,
            })
          }
        >
          {t('appearance.reset')}
        </Button>
      </div>
    </>
  );
};

const SliderField = ({
  id,
  label,
  value,
  min,
  max,
  step,
  onChange,
}: {
  id: string;
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  onChange: (value: number) => void;
}) => (
  <div className="flex flex-col gap-2">
    <div className="flex items-center justify-between">
      <Label htmlFor={id}>{label}</Label>
      <span className="text-sm text-muted-foreground tabular-nums">{percent(value)}</span>
    </div>
    <Slider
      id={id}
      aria-label={label}
      value={[value]}
      min={min}
      max={max}
      step={step}
      onValueChange={([next]) => onChange(next)}
    />
  </div>
);
