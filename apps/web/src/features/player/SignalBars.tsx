import { cn } from 'cn';
import { t } from '../../i18n/index.ts';
import type { Signal } from './session.ts';

export type Level = {
  bars: number;
  tone: 'good' | 'warn' | 'bad' | 'loading';
  label: string;
};

/** 受信を始めているところ（灰色のまま点滅させる） */
export const LOADING: Level = { bars: 0, tone: 'loading', label: t('player.signal.starting') };

/** 直近 10 秒のパケットの欠けの割合から、アンテナの本数と色を決める */
export const signalLevel = (signal: Signal | undefined): Level => {
  if (!signal) return LOADING;
  // まだ 1 つもデータが届いていない（チューナーを開いているところ）。受信が悪いのとは分けて出す
  if (signal.packets === 0 && signal.idleSeconds === 0) return LOADING;
  if (signal.idleSeconds > 5 || signal.packets === 0) {
    return { bars: 0, tone: 'bad', label: t('player.signal.stopped') };
  }
  const rate = signal.errors / signal.packets;
  const percent = (rate * 100).toFixed(2);
  if (rate === 0) return { bars: 4, tone: 'good', label: t('player.signal.good', { percent }) };
  if (rate < 0.0005) return { bars: 3, tone: 'good', label: t('player.signal.good', { percent }) };
  if (rate < 0.005) return { bars: 2, tone: 'warn', label: t('player.signal.fair', { percent }) };
  if (rate < 0.03) return { bars: 1, tone: 'bad', label: t('player.signal.unstable', { percent }) };
  return { bars: 0, tone: 'bad', label: t('player.signal.poor', { percent }) };
};

const TONE = {
  good: 'bg-emerald-500',
  warn: 'bg-amber-400',
  bad: 'bg-red-500',
  loading: 'bg-muted-foreground/40',
} as const;

/** n 本目の棒の色。立っていない棒は薄い灰色にする */
const barColor = (level: Level, n: number) => {
  if (level.tone === 'loading') return TONE.loading;
  return n <= level.bars ? TONE[level.tone] : 'bg-muted-foreground/25';
};

/** チューナーの受信状況をアンテナの本数で表す */
export const SignalBars = ({ signal }: { signal: Signal | undefined }) => (
  <LevelBars level={signalLevel(signal)} />
);

/** 本数と色を決めたアンテナ（C/N から決めたときにも使う） */
export const LevelBars = ({ level }: { level: Level }) => {
  return (
    <span
      className={cn(
        'inline-flex h-4 items-end gap-0.5 align-middle',
        // 読み込み中は灰色のまま点滅させる
        level.tone === 'loading' && 'animate-pulse',
      )}
      role="img"
      aria-label={level.label}
      title={level.label}
    >
      {[1, 2, 3, 4].map((n) => (
        <span
          key={n}
          className={cn(
            'w-1 rounded-sm',
            barColor(level, n),
            // 0 本のときも、色で悪いことが分かるように 1 本目だけ色を付ける
            level.bars === 0 && n === 1 && level.tone === 'bad' && TONE.bad,
          )}
          style={{ height: `${n * 25}%` }}
        />
      ))}
    </span>
  );
};
