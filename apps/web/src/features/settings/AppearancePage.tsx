import { Maximize, MessageSquareText, Pause, Settings, Volume2 } from 'lucide-react';
import { useRecordedList } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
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
    <SettingsPage title={t('appearance.title')} description={t('appearance.description')}>
      <SettingsPanel title={t('appearance.theme')} description={t('appearance.theme.description')}>
        <RadioGroup
          value={theme}
          onValueChange={(value) => setTheme(value as ThemeSetting)}
          className="grid gap-3 sm:grid-cols-3"
        >
          {THEMES.map(([value, key]) => (
            <Label
              key={value}
              htmlFor={`theme-${value}`}
              className="flex cursor-pointer items-center gap-2 rounded-lg border p-3 font-normal has-data-[state=checked]:border-primary has-data-[state=checked]:bg-primary/5"
            >
              <RadioGroupItem
                value={value}
                id={`theme-${value}`}
                className="border-muted-foreground/50 bg-transparent p-0"
              />
              {t(key)}
            </Label>
          ))}
        </RadioGroup>
      </SettingsPanel>
      <CommentSettings />
    </SettingsPage>
  );
};

const percent = (n: number) => `${Math.round(n * 100)}%`;

const CommentSettings = () => {
  const { opacity, scale, heatmap } = useCommentAppearance();
  return (
    <SettingsPanel
      title={t('appearance.comments')}
      description={t('appearance.comments.description')}
      footer={
        <Button
          variant="outline"
          onClick={() =>
            // ずらす秒数はプレイヤーで合わせるものなので、ここでは戻さない
            setCommentAppearance({
              opacity: DEFAULT_COMMENT_APPEARANCE.opacity,
              scale: DEFAULT_COMMENT_APPEARANCE.scale,
              heatmap: DEFAULT_COMMENT_APPEARANCE.heatmap,
            })
          }
        >
          {t('appearance.reset')}
        </Button>
      }
    >
      <CommentPreview opacity={opacity} scale={scale} />
      <div className="grid gap-5 sm:grid-cols-2">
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
      </div>
      <label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3">
        <input
          type="checkbox"
          className="mt-0.5 size-4 accent-primary"
          checked={heatmap}
          onChange={(e) => setCommentAppearance({ heatmap: e.target.checked })}
        />
        <span>
          <span className="block text-sm font-medium">{t('appearance.comments.heatmap')}</span>
          <span className="block text-sm text-muted-foreground">
            {t('appearance.comments.heatmap.description')}
          </span>
        </span>
      </label>
    </SettingsPanel>
  );
};

/** 見本のコメント。流れるもの 2 つ（白と色付き）と、上に固定するもの 1 つ */
const SAMPLES = [
  { text: 'きたああああ', color: '#ffffff', row: 1, left: 52 },
  { text: 'この曲すき', color: '#ffff00', row: 3, left: 18 },
  { text: '888888', color: '#ffffff', row: 0, left: undefined },
] as const;

/**
 * プレイヤーの見た目の見本。最新の録画のサムネイル（なければ放送のような色合いの背景）に、
 * 実際のプレイヤーと同じ大きさの割合でコメントを重ねる
 */
const CommentPreview = ({ opacity, scale }: { opacity: number; scale: number }) => {
  const recorded = useRecordedList({ keyword: '', page: 0 });
  const thumbnail = recorded.data?.records.find((r) => r.thumbnails?.length)?.thumbnails?.[0];
  // 実際のプレイヤーは高さを 12 行に分け、行の 0.8 倍の文字にする。幅 100cqw の 16:9 なら 1 行は 100 / 16 * 9 / 12 cqw
  const fontSize = `${(0.8 * scale * ((100 / 16) * 9)) / 12}cqw`;
  const rowHeight = `${((100 / 16) * 9) / 12}cqw`;
  return (
    <div
      role="img"
      aria-label={t('appearance.comments.preview')}
      className="relative aspect-video w-full overflow-hidden rounded-lg bg-neutral-900 [container-type:inline-size]"
    >
      {thumbnail !== undefined ? (
        <img
          src={thumbnailUrl(thumbnail)}
          alt=""
          className="absolute inset-0 size-full object-cover"
        />
      ) : (
        <div className="absolute inset-0 bg-[radial-gradient(ellipse_at_30%_35%,#f2c9a0_0%,transparent_35%),radial-gradient(ellipse_at_70%_60%,#3d6fa8_0%,transparent_45%),linear-gradient(180deg,#8fb7d9_0%,#c7b08a_55%,#5a4636_100%)]" />
      )}
      <div className="absolute inset-0" style={{ opacity }}>
        {SAMPLES.map((s) => (
          <span
            key={s.text}
            className="jikkyo-comment"
            style={{
              fontSize,
              color: s.color,
              top: `calc(${rowHeight} * ${s.row} * ${scale} + 2%)`,
              left: s.left === undefined ? '50%' : `${s.left}%`,
              transform: s.left === undefined ? 'translateX(-50%)' : undefined,
            }}
          >
            {s.text}
          </span>
        ))}
      </div>
      {/* 操作部の見本 */}
      <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 to-transparent px-[3%] pt-[6%] pb-[2%] text-white">
        <div className="relative h-1 rounded-full bg-white/30">
          <div className="absolute inset-y-0 left-0 w-2/5 rounded-full bg-primary" />
        </div>
        <div className="mt-[1.5%] flex items-center gap-[2.5%] [&_svg]:size-[clamp(14px,3.2cqw,22px)]">
          <Pause />
          <Volume2 />
          <span className="text-[clamp(10px,2.4cqw,14px)] tabular-nums">12:34 / 30:00</span>
          <span className="flex-1" />
          <MessageSquareText />
          <Settings />
          <Maximize />
        </div>
      </div>
    </div>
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
