import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import type { CmEffect } from '../../lib/cmEffect.ts';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import { useExperimental } from '../experimental/useExperimental.ts';
import { cmEffectSetting } from '../player/playerPrefs.ts';

/**
 * ライブ・録画の CM の間の音量と明るさ（0〜100 %）。再生バーに黄色で出している CM の区間に効く。
 * 試験的な機能を表示していなければ効かないので、選べないようにする
 */
const DEFAULT_CM_EFFECT = settingDefaults['kagami.player.cmEffect'];

export const CmEffectSettings = () => {
  const effect = cmEffectSetting.use();
  const shown = useExperimental();
  const set = (patch: Partial<CmEffect>) => cmEffectSetting.set({ ...effect, ...patch });
  return (
    <SettingsPanel
      title={t('cmEffect.title')}
      description={shown ? t('cmEffect.description') : t('cmEffect.disabled')}
      footer={
        <Button
          variant="outline"
          disabled={
            effect.volume === DEFAULT_CM_EFFECT.volume &&
            effect.brightness === DEFAULT_CM_EFFECT.brightness
          }
          onClick={() => cmEffectSetting.set(DEFAULT_CM_EFFECT)}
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
          disabled={!shown}
          onChange={(volume) => set({ volume })}
        />
        <PercentSlider
          id="cm-brightness"
          label={t('cmEffect.brightness')}
          value={effect.brightness}
          disabled={!shown}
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
  disabled,
  onChange,
}: {
  id: string;
  label: string;
  value: number;
  disabled: boolean;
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
      disabled={disabled}
      onValueChange={([next]) => onChange(next)}
    />
  </div>
);
