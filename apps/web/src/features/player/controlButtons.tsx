import { cn } from 'cn';
import { Pause, Play, RotateCcw, RotateCw, Volume1, Volume2, VolumeX } from 'lucide-react';
import type { ReactNode } from 'react';
import { t } from '../../i18n/index.ts';

/**
 * 映像に重ねる操作部の部品。手元のプレイヤー（PlayerControls）と、TV のリモコン（TvControlBar）で同じ見た目にする。
 * どれも何を操作するかは知らず、押されたことを呼ぶ側に伝えるだけ
 */

export const IconButton = ({
  label,
  title = label,
  pressed,
  disabled,
  onClick,
  children,
}: {
  label: string;
  title?: string;
  pressed?: boolean;
  /** 押せない見た目にする。押したときに理由を出せるように、disabled ではなく aria-disabled にする */
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}) => (
  <button
    type="button"
    aria-label={label}
    aria-pressed={pressed}
    aria-disabled={disabled}
    title={title}
    className={cn(
      'flex size-9 items-center justify-center rounded-full border-0 bg-transparent p-0 text-white',
      disabled ? 'cursor-not-allowed opacity-50' : 'hover:bg-white/15',
    )}
    onClick={onClick}
  >
    {children}
  </button>
);

/** 音量（0〜1）に合わせたスピーカーのアイコン */
const VolumeIcon = ({ level }: { level: number }) => {
  if (level === 0) return <VolumeX className="size-5" />;
  if (level < 0.5) return <Volume1 className="size-5" />;
  return <Volume2 className="size-5" />;
};

/**
 * 音量のボタンとスライダー（0〜1）。スライダーはマウスを合わせたときだけ出す。
 * expanded ならいつも出す（タッチで操作するリモコン）
 */
export const VolumeControl = ({
  level,
  muted,
  expanded = false,
  disabled,
  onMute,
  onChange,
  onCommit,
}: {
  /** スライダーに出す音量（0〜1）。ミュート中は 0 を渡す */
  level: number;
  muted: boolean;
  expanded?: boolean;
  disabled?: boolean;
  onMute: () => void;
  /** つまみを動かしているあいだ */
  onChange: (level: number) => void;
  /** つまみを離したとき（同じ値で何度か呼ぶことがある）。なければ onChange だけを呼ぶ */
  onCommit?: (level: number) => void;
}) => (
  <div className="group/volume flex items-center">
    <IconButton
      label={muted ? t('player.unmute') : t('player.mute')}
      disabled={disabled}
      onClick={() => !disabled && onMute()}
    >
      <VolumeIcon level={level} />
    </IconButton>
    <input
      type="range"
      min={0}
      max={1}
      step={expanded ? 0.01 : 0.05}
      value={level}
      disabled={disabled}
      aria-label={t('player.volume')}
      className={cn(
        'accent-white transition-all',
        expanded
          ? 'w-12 @sm:w-20'
          : 'w-0 opacity-0 group-hover/volume:w-20 group-hover/volume:opacity-100 focus-visible:w-20 focus-visible:opacity-100',
      )}
      onChange={(e) => onChange(Number(e.target.value))}
      // タッチで動かすと pointerup の代わりに pointercancel が来ることがあるので、どちらでも送る。
      // フォーカスが外れたときも、送っていない値を残さない
      onPointerUp={(e) => onCommit?.(Number(e.currentTarget.value))}
      onPointerCancel={(e) => onCommit?.(Number(e.currentTarget.value))}
      onKeyUp={(e) => onCommit?.(Number(e.currentTarget.value))}
      onBlur={(e) => onCommit?.(Number(e.currentTarget.value))}
    />
  </div>
);

/** ライブの最新を見ていれば「ライブ」、そうでなければ押すと最新へ戻る「ライブに戻る」 */
export const LiveButton = ({
  atLive,
  disabled,
  onLive,
}: {
  atLive: boolean;
  disabled?: boolean;
  onLive: () => void;
}) => (
  <button
    type="button"
    className={cn(
      'flex shrink-0 items-center gap-1.5 rounded-full border-0 bg-transparent px-2 py-1 text-sm whitespace-nowrap',
      atLive ? 'text-white' : 'text-white/70 hover:bg-white/15',
    )}
    disabled={atLive || disabled}
    onClick={onLive}
  >
    <span className={cn('size-2 rounded-full', atLive ? 'bg-red-600' : 'bg-white/50')} />
    {atLive ? t('player.live') : t('player.backToLive')}
  </button>
);

/**
 * 映像の中央の操作。YouTube のように再生・一時停止の左右に 10 秒戻る・進むを置く。
 * 手元のプレイヤーではタッチの画面だけ（touchOnly）、リモコンではいつも出す
 */
export const CenterControls = ({
  paused,
  shown,
  touchOnly = true,
  forwardBlocked,
  disabled,
  onPlay,
  onSeek,
  onBlocked,
}: {
  paused: boolean;
  shown: boolean;
  touchOnly?: boolean;
  /** ライブの最新を見ていて、先へ進めない */
  forwardBlocked: boolean;
  disabled?: boolean;
  onPlay: () => void;
  onSeek: (seconds: number) => void;
  onBlocked: (message: string) => void;
}) => (
  <div
    className={cn(
      'absolute top-1/2 left-1/2 -translate-1/2 items-center gap-[clamp(1.5rem,10cqw,4rem)] transition-opacity duration-200',
      touchOnly ? 'hidden pointer-coarse:flex' : 'flex',
      shown ? 'opacity-100' : 'pointer-events-none opacity-0',
    )}
  >
    <SkipButton
      direction="back"
      label={t('player.rewind')}
      disabled={disabled}
      onClick={() => !disabled && onSeek(-10)}
    />
    <button
      type="button"
      aria-label={paused ? t('player.play') : t('player.pause')}
      aria-disabled={disabled}
      className={cn(
        'flex size-16 items-center justify-center rounded-full border-0 bg-black/50 p-0 text-white',
        disabled && 'text-white/35',
      )}
      onClick={() => !disabled && onPlay()}
    >
      {paused ? (
        <Play className="size-8 translate-x-0.5 fill-current" />
      ) : (
        <Pause className="size-8 fill-current" />
      )}
    </button>
    <SkipButton
      direction="forward"
      label={forwardBlocked ? t('player.forward.atLive') : t('player.forward')}
      disabled={disabled || forwardBlocked}
      onClick={() => {
        if (disabled) return;
        if (forwardBlocked) onBlocked(t('player.forward.atLive'));
        else onSeek(10);
      }}
    />
  </div>
);

const SkipButton = ({
  direction,
  label,
  disabled,
  onClick,
}: {
  direction: 'back' | 'forward';
  label: string;
  /** 押せない見た目にする。押したときに理由を出せるように、disabled ではなく aria-disabled にする */
  disabled?: boolean;
  onClick: () => void;
}) => {
  const Icon = direction === 'back' ? RotateCcw : RotateCw;
  return (
    <button
      type="button"
      aria-label={label}
      aria-disabled={disabled}
      className={cn(
        'relative flex size-12 items-center justify-center rounded-full border-0 bg-black/50 p-0 text-white',
        disabled && 'text-white/35',
      )}
      onClick={onClick}
    >
      <Icon className="size-8" strokeWidth={1.75} />
      <span className="absolute pt-0.5 text-[0.6rem] font-bold">10</span>
    </button>
  );
};
