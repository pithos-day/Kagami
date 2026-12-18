import { cn } from 'cn';
import {
  AudioLines,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock,
  Gauge,
  History,
  type LucideIcon,
  ScanSearch,
  SlidersHorizontal,
  UnfoldHorizontal,
} from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { t } from '../../i18n/index.ts';
import {
  clampRate,
  formatRate,
  MAX_RATE,
  MIN_RATE,
  RATE_PRESETS,
  RATE_STEP,
} from './playerPrefs.ts';
import type { AudioTrack } from './session.ts';

export type AudioSetting = { value: AudioTrack; onChange: (value: AudioTrack) => void };
export type QualitySetting = { names: string[]; value: string; onChange: (value: string) => void };
export type SpeedSetting = { value: number; onChange: (value: number) => void };
export type ToggleSetting = { value: boolean; onChange: (value: boolean) => void };

type Panel = 'root' | 'audio' | 'quality' | 'speed';

const AUDIO_LABELS: Record<AudioTrack, () => string> = {
  main: () => t('player.audio.main'),
  sub: () => t('player.audio.sub'),
};

const speedLabel = (rate: number) =>
  rate === 1 ? t('player.speed.normal') : t('player.speed.value', { rate: formatRate(rate) });

/**
 * YouTube のような設定メニュー。最初は項目と今の値を並べ、押すとその項目の選択肢（サブメニュー）を開く。
 * on / off の項目はその場で切り替える
 */
export const SettingsMenu = ({
  audio,
  quality,
  speed,
  clock,
  beforeProgram,
  unrecorded,
  cmDetection,
  onClose,
}: {
  audio: AudioSetting | undefined;
  quality: QualitySetting | undefined;
  speed: SpeedSetting | undefined;
  clock: ToggleSetting | undefined;
  /** ライブで、番組の開始より前を再生バーとコメントリストに出すか */
  beforeProgram?: ToggleSetting;
  /** 録画で、録っていない部分まで再生バーを伸ばすか */
  unrecorded?: ToggleSetting;
  /** CM の区間を使うか（再生バーの印、スキップ、音量と明るさ）。CM の流れないチャンネルでは渡さない */
  cmDetection?: ToggleSetting;
  onClose: () => void;
}) => {
  const [panel, setPanel] = useState<Panel>('root');
  const back = () => setPanel('root');

  return (
    <div className="absolute right-3 bottom-[calc(100%-1.5rem)] z-10 max-h-[calc(100cqh-4rem)] w-72 max-w-[calc(100cqw-1.5rem)] overflow-y-auto rounded-xl bg-black/90 py-2 text-sm shadow-lg">
      {panel === 'root' && (
        <>
          {clock && (
            <ToggleItem
              icon={Clock}
              label={t('player.clock')}
              value={clock.value}
              onChange={clock.onChange}
            />
          )}
          {beforeProgram && (
            <ToggleItem
              icon={History}
              label={t('player.beforeProgram')}
              value={beforeProgram.value}
              onChange={beforeProgram.onChange}
            />
          )}
          {unrecorded && (
            <ToggleItem
              icon={UnfoldHorizontal}
              label={t('player.unrecorded')}
              value={unrecorded.value}
              onChange={unrecorded.onChange}
            />
          )}
          {cmDetection && (
            <ToggleItem
              icon={ScanSearch}
              label={t('player.cmDetection')}
              value={cmDetection.value}
              onChange={cmDetection.onChange}
            />
          )}
          {audio && (
            <RootItem
              icon={AudioLines}
              label={t('player.audio')}
              value={AUDIO_LABELS[audio.value]()}
              onClick={() => setPanel('audio')}
            />
          )}
          {speed && (
            <RootItem
              icon={Gauge}
              label={t('player.speed')}
              value={speedLabel(speed.value)}
              onClick={() => setPanel('speed')}
            />
          )}
          {quality && (
            <RootItem
              icon={SlidersHorizontal}
              label={t('player.quality')}
              value={quality.value}
              onClick={() => setPanel('quality')}
            />
          )}
        </>
      )}
      {panel === 'audio' && audio && (
        <SubPanel title={t('player.audio')} onBack={back}>
          {(['main', 'sub'] as const).map((value) => (
            <Choice
              key={value}
              selected={audio.value === value}
              onClick={() => {
                audio.onChange(value);
                onClose();
              }}
            >
              {AUDIO_LABELS[value]()}
            </Choice>
          ))}
        </SubPanel>
      )}
      {panel === 'quality' && quality && (
        <SubPanel title={t('player.quality')} onBack={back}>
          {quality.names.map((name) => (
            <Choice
              key={name}
              selected={quality.value === name}
              onClick={() => {
                quality.onChange(name);
                onClose();
              }}
            >
              {name}
            </Choice>
          ))}
        </SubPanel>
      )}
      {panel === 'speed' && speed && (
        <SubPanel title={t('player.speed')} onBack={back}>
          <SpeedPanel speed={speed} />
        </SubPanel>
      )}
    </div>
  );
};

const RootItem = ({
  icon: Icon,
  label,
  value,
  onClick,
}: {
  icon: LucideIcon;
  label: string;
  value: string;
  onClick: () => void;
}) => (
  <button
    type="button"
    className="flex w-full items-center gap-3 border-0 bg-transparent px-4 py-2.5 text-left text-white hover:bg-white/15"
    onClick={onClick}
  >
    <Icon className="size-5 shrink-0" />
    <span className="flex-1">{label}</span>
    <span className="truncate text-white/80">{value}</span>
    <ChevronRight className="size-4 shrink-0 text-white/80" />
  </button>
);

const ToggleItem = ({
  icon: Icon,
  label,
  value,
  onChange,
}: {
  icon: LucideIcon;
  label: string;
  value: boolean;
  onChange: (value: boolean) => void;
}) => (
  <button
    type="button"
    role="switch"
    aria-checked={value}
    className="flex w-full items-center gap-3 border-0 bg-transparent px-4 py-2.5 text-left text-white hover:bg-white/15"
    onClick={() => onChange(!value)}
  >
    <Icon className="size-5 shrink-0" />
    <span className="flex-1">{label}</span>
    <span
      aria-hidden
      className={cn(
        'relative h-5 w-9 shrink-0 rounded-full transition-colors',
        value ? 'bg-primary' : 'bg-white/25',
      )}
    >
      <span
        className={cn(
          'absolute top-0.5 size-4 rounded-full transition-all',
          value ? 'left-4.5 bg-white' : 'left-0.5 bg-white/80',
        )}
      />
    </span>
  </button>
);

const SubPanel = ({
  title,
  onBack,
  children,
}: {
  title: string;
  onBack: () => void;
  children: ReactNode;
}) => (
  <div>
    <button
      type="button"
      aria-label={t('player.menu.back')}
      className="mb-1 flex w-full items-center gap-2 border-0 border-b border-solid border-white/20 bg-transparent px-3 pt-1 pb-2.5 text-left font-medium text-white hover:bg-white/10"
      onClick={onBack}
    >
      <ChevronLeft className="size-5" />
      {title}
    </button>
    {children}
  </div>
);

const Choice = ({
  selected,
  onClick,
  children,
}: {
  selected: boolean;
  onClick: () => void;
  children: ReactNode;
}) => (
  <button
    type="button"
    aria-pressed={selected}
    className="flex w-full items-center gap-3 border-0 bg-transparent px-4 py-2.5 text-left text-white hover:bg-white/15"
    onClick={onClick}
  >
    <span className="flex w-5 shrink-0 justify-center">
      {selected && <Check className="size-4" />}
    </span>
    {children}
  </button>
);

/** 再生速度。スライダーで 0.05 刻みに、ボタンできりのよい速度に合わせる */
const SpeedPanel = ({ speed }: { speed: SpeedSetting }) => (
  <div className="flex flex-col gap-3 px-4 pt-2 pb-1">
    <p className="m-0 text-center text-lg font-medium tabular-nums">
      {t('player.speed.value', { rate: formatRate(speed.value) })}
    </p>
    <input
      type="range"
      min={MIN_RATE}
      max={MAX_RATE}
      step={RATE_STEP}
      value={speed.value}
      aria-label={t('player.speed')}
      title={t('player.speed.custom')}
      className="w-full accent-white"
      onChange={(e) => speed.onChange(clampRate(Number(e.target.value)))}
    />
    <div className="grid grid-cols-5 gap-1.5">
      {RATE_PRESETS.map((rate) => (
        <button
          key={rate}
          type="button"
          aria-pressed={speed.value === rate}
          className={cn(
            'rounded-full border-0 px-0 py-1 text-xs tabular-nums',
            speed.value === rate
              ? 'bg-white text-neutral-900'
              : 'bg-white/15 text-white hover:bg-white/25',
          )}
          onClick={() => speed.onChange(rate)}
        >
          {rate === 1 ? t('player.speed.normal') : formatRate(rate)}
        </button>
      ))}
    </div>
  </div>
);
