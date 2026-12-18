import { CheckboxField } from '../../components/CheckboxField.tsx';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import type { CmEffect } from '../../lib/cmEffect.ts';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import { useSetting } from '../../lib/settingTarget.tsx';
import { autoSkipCmSetting, cmDetectionSetting, cmEffectSetting } from '../player/playerPrefs.ts';

/** CM の区間を使うか（プレイヤーとリモコンの設定メニューの「CM 検出」と同じ設定） */
export const CmDetectionSettings = () => {
  const [detection, setDetection] = useSetting(cmDetectionSetting);
  return (
    <SettingsPanel title={t('cmDetection.title')}>
      <CheckboxField
        label={t('cmDetection.label')}
        description={t('cmDetection.description')}
        checked={detection}
        onChange={setDetection}
      />
    </SettingsPanel>
  );
};

/** 録画とタイムシフトで、CM の区間に入ったら自動で終わりまで飛ばすか */
export const CmAutoSkipSettings = () => {
  const [autoSkip, setAutoSkip] = useSetting(autoSkipCmSetting);
  return (
    <SettingsPanel title={t('cmAutoSkip.title')}>
      <CheckboxField
        label={t('cmAutoSkip.label')}
        description={t('cmAutoSkip.description')}
        checked={autoSkip}
        onChange={setAutoSkip}
      />
    </SettingsPanel>
  );
};

const DEFAULT_CM_EFFECT = settingDefaults['kagami.player.cmEffect'];

/**
 * ライブ・録画の CM の間の音量と明るさ（0〜100 %）。再生バーに黄色で出している CM の区間に効く
 */
export const CmEffectSettings = () => {
  const [effect, setEffect] = useSetting(cmEffectSetting);
  const set = (patch: Partial<CmEffect>) => setEffect({ ...effect, ...patch });
  return (
    <SettingsPanel
      title={t('cmEffect.title')}
      description={t('cmEffect.description')}
      footer={
        <Button
          variant="outline"
          disabled={
            effect.volume === DEFAULT_CM_EFFECT.volume &&
            effect.brightness === DEFAULT_CM_EFFECT.brightness
          }
          onClick={() => setEffect(DEFAULT_CM_EFFECT)}
        >
          {t('appearance.reset')}
        </Button>
      }
    >
      <div className="grid gap-5 sm:grid-cols-2">
        <PercentSlider
          id="cm-volume"
          label={t('cmEffect.volume')}
          value={effect.volume}
          onChange={(volume) => set({ volume })}
        />
        <PercentSlider
          id="cm-brightness"
          label={t('cmEffect.brightness')}
          value={effect.brightness}
          onChange={(brightness) => set({ brightness })}
        />
      </div>
    </SettingsPanel>
  );
};

const PercentSlider = ({
  id,
  label,
  value,
  onChange,
}: {
  id: string;
  label: string;
  value: number;
  onChange: (value: number) => void;
}) => (
  <div className="flex flex-col gap-2">
    <div className="flex items-center justify-between">
      <Label htmlFor={id}>{label}</Label>
      <span className="text-sm text-muted-foreground tabular-nums">{value}%</span>
    </div>
    <Slider
      id={id}
      aria-label={label}
      value={[value]}
      min={0}
      max={100}
      step={5}
      onValueChange={([next]) => onChange(next)}
    />
  </div>
);
