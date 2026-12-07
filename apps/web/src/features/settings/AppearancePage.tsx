import { Maximize, MessageSquareText, Pause, Settings, Volume2 } from 'lucide-react';
import { useExperimentalSettings } from '../../api/kagami/experimental.ts';
// 見本の背景。Unsplash の写真（Unsplash License、https://unsplash.com/license）を縮小したもの
// 元: https://images.unsplash.com/photo-1501785888041-af3ef285b470
import previewImage from '../../assets/preview-landscape.jpg';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { RadioGroup, RadioGroupItem } from '../../components/ui/radio-group.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import { type ThemeSetting, useThemeSetting } from '../../lib/theme.ts';
import { showExperimentalSetting } from '../experimental/useExperimental.ts';
import {
  DEFAULT_COMMENT_APPEARANCE,
  setCommentAppearance,
  useCommentAppearance,
} from '../jikkyo/commentStyle.ts';
import { type ScreenshotOverlay, screenshotOverlaySetting } from '../player/playerPrefs.ts';
import { clipboardImageUnavailable } from '../player/screenshot.ts';
import { useScreenshotClipboardSetting } from '../player/useScreenshotSetting.ts';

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
      <PlayerSettings />
      <ExperimentalSettings />
    </SettingsPage>
  );
};

const OVERLAYS = [
  ['captions', 'appearance.player.screenshotOverlay.captions'],
  ['comments', 'appearance.player.screenshotOverlay.comments'],
  ['clock', 'appearance.player.screenshotOverlay.clock'],
] as const satisfies readonly (readonly [keyof ScreenshotOverlay, string])[];

/** プレイヤーの設定。スクリーンショットに重ねるものと、クリップボードにもコピーするか */
const PlayerSettings = () => {
  const [copy, setCopy] = useScreenshotClipboardSetting();
  const overlay = screenshotOverlaySetting.use();
  // コピーできないブラウザ・開き方では、オンにできないようにして理由を出す
  const unavailableReason = clipboardImageUnavailable();
  return (
    <SettingsPanel title={t('appearance.player')} description={t('appearance.player.description')}>
      <fieldset className="m-0 flex flex-col gap-2 rounded-lg border p-3">
        <legend className="px-1 text-sm font-medium">
          {t('appearance.player.screenshotOverlay')}
        </legend>
        <p className="m-0 text-sm text-muted-foreground">
          {t('appearance.player.screenshotOverlay.description')}
        </p>
        <div className="flex flex-wrap gap-x-5 gap-y-2">
          {OVERLAYS.map(([key, label]) => (
            <label key={key} className="flex cursor-pointer items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="size-4 accent-primary"
                checked={overlay[key]}
                onChange={(e) =>
                  screenshotOverlaySetting.set({ ...overlay, [key]: e.target.checked })
                }
              />
              {t(label)}
            </label>
          ))}
        </div>
      </fieldset>
      <label
        className={`flex items-start gap-3 rounded-lg border p-3 ${unavailableReason !== undefined ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}`}
      >
        <input
          type="checkbox"
          className="mt-0.5 size-4 accent-primary"
          checked={copy && unavailableReason === undefined}
          disabled={unavailableReason !== undefined}
          onChange={(e) => setCopy(e.target.checked)}
        />
        <span>
          <span className="block text-sm font-medium">
            {t('appearance.player.screenshotClipboard')}
          </span>
          <span className="block text-sm text-muted-foreground">
            {unavailableReason ?? t('appearance.player.screenshotClipboard.description')}
          </span>
        </span>
      </label>
    </SettingsPanel>
  );
};

/**
 * 試験的な機能を表示するか。管理者がアプリ全体で有効にしていなければ選べないようにして、理由を出す。
 * アプリの設定がまだ読めていないときは止めない
 */
const ExperimentalSettings = () => {
  const settings = useExperimentalSettings();
  const show = showExperimentalSetting.use();
  const disabled = settings.data?.enabled === false;
  return (
    <SettingsPanel
      title={t('appearance.experimental')}
      description={t('appearance.experimental.description')}
    >
      <CheckboxField
        label={t('appearance.experimental.show')}
        description={
          disabled
            ? t('appearance.experimental.disabled')
            : t('appearance.experimental.show.description')
        }
        checked={show && !disabled}
        disabled={disabled}
        onChange={showExperimentalSetting.set}
      />
    </SettingsPanel>
  );
};

const percent = (n: number) => `${Math.round(n * 100)}%`;

const CheckboxField = ({
  label,
  description,
  checked,
  disabled = false,
  onChange,
}: {
  label: string;
  description: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (value: boolean) => void;
}) => (
  <label
    className={`flex items-start gap-3 rounded-lg border p-3 ${disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}`}
  >
    <input
      type="checkbox"
      className="mt-0.5 size-4 accent-primary"
      checked={checked}
      disabled={disabled}
      onChange={(e) => onChange(e.target.checked)}
    />
    <span>
      <span className="block text-sm font-medium">{label}</span>
      <span className="block text-sm text-muted-foreground">{description}</span>
    </span>
  </label>
);

const CommentSettings = () => {
  const { opacity, scale, heatmap, colors, sizes, positions } = useCommentAppearance();
  return (
    <SettingsPanel
      title={t('appearance.comments')}
      description={t('appearance.comments.description')}
      footer={
        <Button variant="outline" onClick={() => setCommentAppearance(DEFAULT_COMMENT_APPEARANCE)}>
          {t('appearance.reset')}
        </Button>
      }
    >
      <CommentPreview
        opacity={opacity}
        scale={scale}
        colors={colors}
        sizes={sizes}
        positions={positions}
      />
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
      <CheckboxField
        label={t('appearance.comments.color')}
        description={t('appearance.comments.color.description')}
        checked={colors}
        onChange={(value) => setCommentAppearance({ colors: value })}
      />
      <CheckboxField
        label={t('appearance.comments.sizeCommand')}
        description={t('appearance.comments.sizeCommand.description')}
        checked={sizes}
        onChange={(value) => setCommentAppearance({ sizes: value })}
      />
      <CheckboxField
        label={t('appearance.comments.positionCommand')}
        description={t('appearance.comments.positionCommand.description')}
        checked={positions}
        onChange={(value) => setCommentAppearance({ positions: value })}
      />
      <CheckboxField
        label={t('appearance.comments.heatmap')}
        description={t('appearance.comments.heatmap.description')}
        checked={heatmap}
        onChange={(value) => setCommentAppearance({ heatmap: value })}
      />
    </SettingsPanel>
  );
};

/**
 * 見本のコメント。流れるもの 3 つ（白・白・黄色）と、よくある使い方の「赤・大きい・下に固定」1 つ。
 * 位置の指定を出さないときは、固定するものも flow の位置に流れるコメントとして置く
 */
const SAMPLES = [
  { text: 'きたああああ', color: '#ffffff', size: 1, row: 1, left: 52 },
  { text: 'この曲すき', color: '#ffff00', size: 1, row: 3, left: 18 },
  { text: '888888', color: '#ffffff', size: 1, row: 0, left: 8 },
  {
    text: '神回確定',
    color: '#ff0000',
    size: 1.4,
    fixed: 'shita',
    flow: { row: 5, left: 60 },
  },
] as const;

/**
 * プレイヤーの見た目の見本。テレビの映像のような明るさ・色合いの風景写真に、
 * 実際のプレイヤーと同じ大きさの割合でコメントを重ねる
 */
const CommentPreview = ({
  opacity,
  scale,
  colors,
  sizes,
  positions,
}: {
  opacity: number;
  scale: number;
  colors: boolean;
  sizes: boolean;
  positions: boolean;
}) => {
  // 実際のプレイヤーは高さを 12 行に分け、行の 0.8 倍の文字にする。幅 100cqw の 16:9 なら 1 行は 100 / 16 * 9 / 12 cqw
  const fontSize = (size: number) =>
    `${(0.8 * scale * (sizes ? size : 1) * ((100 / 16) * 9)) / 12}cqw`;
  const rowHeight = `${((100 / 16) * 9) / 12}cqw`;
  return (
    <div
      role="img"
      aria-label={t('appearance.comments.preview')}
      className="relative aspect-video w-full overflow-hidden rounded-lg bg-neutral-900 [container-type:inline-size]"
    >
      <img src={previewImage} alt="" className="absolute inset-0 size-full object-cover" />
      <div className="absolute inset-0" style={{ opacity }}>
        {SAMPLES.map((s) => {
          const size = fontSize(s.size);
          const color = colors ? s.color : '#ffffff';
          // 下に固定するものは、実際のプレイヤーと同じく一番下に中央寄せで出す（操作部とも同じように重なる）
          if ('fixed' in s && positions) {
            return (
              <span
                key={s.text}
                className="jikkyo-comment"
                style={{
                  fontSize: size,
                  color,
                  top: 'auto',
                  bottom: 0,
                  left: '50%',
                  transform: 'translateX(-50%)',
                }}
              >
                {s.text}
              </span>
            );
          }
          const { row, left } = 'flow' in s ? s.flow : s;
          return (
            <span
              key={s.text}
              className="jikkyo-comment"
              style={{
                fontSize: size,
                color,
                top: `calc(${rowHeight} * ${row} * ${scale} + 2%)`,
                left: `${left}%`,
              }}
            >
              {s.text}
            </span>
          );
        })}
      </div>
      {/* 操作部の見本 */}
      <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/70 to-transparent px-[3%] pt-[6%] pb-[2%] text-white">
        {/* 実際の再生バーと同じく、再生位置に丸を出す */}
        <div className="relative flex h-3 items-center">
          <div className="relative h-1 w-full rounded-full bg-white/30">
            <div className="absolute inset-y-0 left-0 w-2/5 rounded-full bg-primary" />
          </div>
          <div className="absolute left-2/5 size-3 -translate-x-1/2 rounded-full bg-primary" />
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
