import { cn } from 'cn';
import {
  Captions,
  CaptionsOff,
  MessageSquareOff,
  MessageSquareText,
  Monitor,
  MonitorOff,
  Settings,
  SkipForward,
} from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import type { Tv, TvControl } from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { clamp } from '../../lib/clamp.ts';
import { useShortcutBindings } from '../../lib/shortcutSetting.ts';
import {
  bindingFromEvent,
  commandForKey,
  isTypingTarget,
  type ShortcutCommand,
  withShortcut,
} from '../../lib/shortcuts.ts';
import type { Span } from '../../lib/span.ts';
import {
  currentTransport,
  estimateWall,
  seekSettled,
  seekTarget,
  transportBar,
  transportCm,
  transportCmSkip,
  transportLabel,
  transportPointLabel,
} from '../../lib/tvTransport.ts';
import { useNow } from '../../lib/useNow.ts';
import {
  CenterControls,
  IconButton,
  LiveButton,
  VolumeControl,
} from '../player/controlButtons.tsx';
import { useControlsVisibility } from '../player/controlsVisibility.ts';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { type Bar, SeekBarView } from '../player/SeekBar.tsx';
import {
  type AudioSetting,
  type QualitySetting,
  SettingsMenu,
  type ToggleSetting,
} from '../player/SettingsMenu.tsx';

/** 押せないボタンを押したときの理由を出しておく時間 */
const NOTICE_MS = 3000;
/** キーで音量を上げ下げする幅（%） */
const VOLUME_STEP = 5;

/**
 * リモコンから TV の再生位置を読んだり動かしたりするもの（プレイヤーの PlaybackHandle と同じ形）。
 * TV の報告から見積もり、動かすときは TV にシークを送る。まだ報告がなければ undefined
 */
export const useTvPlayback = (
  tv: Tv,
  receivedAt: number,
  send: (c: TvControl) => void,
): { handle: PlaybackHandle; seek: (wall: number) => number } | undefined => {
  const transport = currentTransport(tv);
  if (!transport) return undefined;
  const playing = tv.playback?.status === 'playing';
  const seek = (wall: number) => {
    const target = seekTarget(wall, transport);
    send({ transport: { action: 'seek', wall: target } });
    return target;
  };
  return {
    handle: {
      wallTime: () => estimateWall(transport, receivedAt, Date.now(), playing),
      seek: (wall) => void seek(wall),
      ranges: () => (transport.ranges ?? []).map(([from, to]) => ({ from, to })),
    },
    seek,
  };
};

/**
 * TV の画面に見立てた 16:9 の枠と、プレイヤーと同じ操作部（再生バー・再生と一時停止・10 秒戻る・進む・音量・
 * ライブに戻る・字幕・実況コメント）。操作はどれも TV に送る。
 * children は枠の中の映像（TV と同じ場面を流すプレビュー）で、操作部を出しているかを受け取る。
 * 手元に映像を出しているあいだは、プレイヤーと同じく映像を押すと操作部を出し入れし、TV が流していれば
 * しばらくで隠す。receivedAt は TV の状態を受け取った時刻
 */
export const TvControlBar = ({
  tv,
  receivedAt,
  disabled,
  programStart,
  send,
  children,
  preview,
  cm,
  cmDetection,
  audio,
  quality,
}: {
  tv: Tv;
  receivedAt: number;
  disabled: boolean;
  /** ライブで放送中の番組の開始。時間をそこからの時間で出す */
  programStart?: number;
  send: (c: TvControl) => void;
  children?: (controlsShown: boolean) => ReactNode;
  /** 手元に TV と同じ場面の映像（children）を出すかの切り替え */
  preview?: { on: boolean; onToggle: () => void };
  /** TV が流しているものの CM の区間（放送時刻）。再生バーに出し、CM の中にいれば「CM をスキップ」を出す */
  cm?: readonly Span[];
  /** TV の「CM 検出」の切り替え（TV の外観設定）。渡すと、プレイヤーと同じ設定メニューに出す */
  cmDetection?: ToggleSetting;
  /** TV で聞く音声。流しているもので選べなければ渡さない */
  audio?: AudioSetting;
  /** TV が変換して流す画質。流しているもので選べなければ渡さない */
  quality?: QualitySetting;
}) => {
  const now = useNow(250);
  const [menuOpen, setMenuOpen] = useState(false);
  const transport = currentTransport(tv);
  const playback = useTvPlayback(tv, receivedAt, send);
  // 送ったシークの行き先を、TV が動いたと報告するまで出す（送った直後の古い報告でバーが戻らないように）
  const [pending, setPending] = useState<{ wall: number; at: number }>();
  useEffect(() => {
    if (pending && seekSettled(pending, transport, receivedAt, now)) setPending(undefined);
  }, [pending, transport, receivedAt, now]);
  // 音量のつまみを動かしているあいだは手元の値を出し、離したときに送る
  const [volume, setVolume] = useState<number>();
  const [notice, setNotice] = useState<string>();
  const noticeTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(noticeTimer.current), []);
  const flash = (message: string) => {
    setNotice(message);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(undefined), NOTICE_MS);
  };

  const { settings } = tv;
  const live = !tv.recorded;
  const playing = tv.playback?.status === 'playing';
  const wall = transport
    ? (pending?.wall ?? estimateWall(transport, receivedAt, now, playing))
    : undefined;
  const seekTo = (target: number) => {
    if (playback) setPending({ wall: playback.seek(target), at: Date.now() });
  };
  const atLive = live && transport?.atLive === true && !transport.paused && pending === undefined;
  const paused = transport?.paused ?? false;
  const controlsDisabled = disabled || !transport;
  // 操作部を隠せるのは、手元に映像を出しているときだけ。TV が止めている・まだ流れていないあいだは出したままにする
  const autoHide = preview?.on === true && tv.power;
  const { visible, show, hide } = useControlsVisibility(
    !autoHide || !transport || paused || !playing,
  );
  // 設定メニューを開いているあいだと、音量のつまみを動かしているあいだは隠さない
  const controlsShown = !autoHide || visible || menuOpen || volume !== undefined;
  // 隠した操作部は押せなくする（見えないボタンを押して、TV に操作を送らないように）
  const hiddenClass = cn(
    'transition-opacity duration-200',
    controlsShown ? 'opacity-100' : 'pointer-events-none opacity-0',
  );
  const tapAreaRef = useRef<HTMLButtonElement>(null);

  const bar: Bar | undefined =
    transport && wall !== undefined
      ? (() => {
          const layout = transportBar(transport, wall, live, now);
          return {
            position: layout.position,
            ranges: layout.ranges,
            maxSeekable: layout.maxSeekable,
            cm: transportCm(transport, cm, live, now),
            seek: (r) => seekTo(layout.wallAt(r)),
            label: (r) => transportPointLabel(transport, layout.wallAt(r), live, programStart),
          };
        })()
      : undefined;

  const cmSkip =
    transport && wall !== undefined
      ? transportCmSkip(transport, cm, wall, { live, atLive, now })
      : undefined;

  const togglePlay = () => send({ transport: { action: paused ? 'play' : 'pause' } });
  const level = volume ?? (settings.muted ? 0 : settings.volume / 100);
  const commitVolume = (v: number) => {
    // 動かしていなければ送らない（離したときとフォーカスが外れたときの両方で呼ばれる）
    if (volume === undefined) return;
    setVolume(undefined);
    const next = Math.round(v * 100);
    send({ volume: next, muted: next === 0 });
  };
  const toggleMute = () =>
    // 音量 0 で音を出すときは、プレイヤーと同じく半分にする
    send(
      settings.muted && settings.volume === 0
        ? { muted: false, volume: 50 }
        : { muted: !settings.muted },
    );

  const seekBy = (seconds: number) => {
    if (wall === undefined) return;
    if (seconds > 0 && atLive) return flash(t('player.forward.atLive'));
    seekTo(wall + seconds * 1000);
  };
  /** 音量を step（%）だけ上げ下げする（ミュートしていれば解く） */
  const changeVolume = (step: number) => {
    const next = clamp(Math.round(level * 100) + step, 0, 100);
    send({ volume: next, muted: next === 0 });
  };
  const goLive = () => {
    setPending(undefined);
    send({ transport: { action: 'live' } });
  };

  const bindings = useShortcutBindings();
  // キーの操作。TV の再生位置がまだ分からないときの再生の操作など、使えないものは undefined にしてキーを奪わない
  const actions: Partial<Record<ShortcutCommand, () => void>> = {
    playPause: transport && togglePlay,
    seekBack: transport && (() => seekBy(-10)),
    seekForward: transport && (() => seekBy(10)),
    live: live && transport && !atLive ? goLive : undefined,
    skipCm: cmSkip !== undefined ? () => seekTo(cmSkip) : undefined,
    volumeUp: () => changeVolume(VOLUME_STEP),
    volumeDown: () => changeVolume(-VOLUME_STEP),
    mute: toggleMute,
    captions: () => send({ captions: !settings.captions }),
    comments: () => send({ comments: !settings.comments }),
  };
  const keyHandler = useRef<(e: KeyboardEvent) => void>(undefined);
  keyHandler.current = (e) => {
    if (disabled || !tv.power || e.defaultPrevented || e.isComposing) return;
    const target = e.target as Element | null;
    // 入力欄・スライダー・ダイアログの中では、キーを奪わない
    if (isTypingTarget(target) || target?.closest?.('dialog, [role="dialog"]')) return;
    if (document.querySelector('dialog[open]')) return;
    // ボタンやリンクにフォーカスがあるときの Space と Enter は、それを押すのに使う
    const binding = bindingFromEvent(e);
    if (
      (binding === 'space' || binding === 'enter') &&
      target?.closest?.('button, a, summary, [role="button"], [role="tab"]')
    )
      return;
    const command = commandForKey(e, bindings, 'remote');
    const action = command && actions[command];
    if (!action) return;
    e.preventDefault();
    // 押し続けたときは、操作のたびに TV へ送らないよう、最初の 1 回だけにする（スクロールはさせない）
    if (e.repeat) return;
    action();
    show();
  };
  // ページのどこにフォーカスがあっても（何も選んでいなくても）受ける
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => keyHandler.current?.(e);
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);

  return (
    <div
      className={cn(
        'relative aspect-video w-full overflow-hidden rounded-lg bg-black text-white select-none [container-type:size]',
        !controlsShown && 'cursor-none',
      )}
      // タッチでは指が少し動いただけでも pointermove が来るので、操作部を出すのはマウスのときだけにする
      onPointerMove={(e) => {
        if (e.pointerType === 'mouse') show();
      }}
      onPointerDown={(e) => {
        // 操作部のボタンなどに触れている間は隠さない
        if (e.pointerType !== 'mouse' && e.target !== tapAreaRef.current) show();
      }}
    >
      {children?.(controlsShown)}
      {/*
       * 映像の部分。押すと操作部を出し入れする。マウスで押しても、プレイヤーのように再生・一時停止はしない
       * （TV に送ることになるので、中央のボタンで行う）
       */}
      {autoHide && (
        <button
          ref={tapAreaRef}
          type="button"
          aria-label={visible ? t('tv.preview.hideControls') : t('tv.preview.showControls')}
          className="absolute inset-0 cursor-[inherit] border-0 bg-transparent p-0"
          onClick={() => {
            if (menuOpen) return setMenuOpen(false);
            if (visible) hide();
            else show();
          }}
        />
      )}
      {!tv.power && (
        <p className="absolute inset-0 m-0 flex items-center justify-center text-sm text-white/70">
          {t('tv.status.off')}
        </p>
      )}
      {tv.power && !transport && (
        <p
          className="pointer-events-none absolute inset-x-0 top-1/3 m-0 text-center text-sm text-white/70"
          role="status"
        >
          {t('tv.transport.waiting')}
        </p>
      )}
      {transport && (
        <CenterControls
          paused={paused}
          shown={controlsShown}
          touchOnly={false}
          forwardBlocked={atLive}
          disabled={disabled}
          onPlay={togglePlay}
          onSeek={(seconds) => wall !== undefined && seekTo(wall + seconds * 1000)}
          onBlocked={flash}
        />
      )}
      {/* 手元の映像の出し入れは、操作部の列が狭いので右上に置く */}
      {preview && (
        <div className={cn('absolute top-1 right-1 z-[1]', hiddenClass)}>
          <IconButton
            label={preview.on ? t('tv.preview.hide') : t('tv.preview.show')}
            pressed={preview.on}
            onClick={preview.onToggle}
          >
            {preview.on ? <Monitor className="size-5" /> : <MonitorOff className="size-5" />}
          </IconButton>
        </div>
      )}
      {/* 中央の大きなボタンや操作部と重ならないよう、左上に出す。プレイヤーと同じく、操作部を隠していても出す */}
      {cmSkip !== undefined && (
        <button
          type="button"
          className="absolute top-2 left-2 z-[1] flex items-center gap-1.5 rounded border border-white/30 bg-black/70 py-2 pr-3 pl-4 text-sm text-white enabled:hover:bg-black/85 disabled:opacity-50"
          disabled={disabled}
          onClick={() => seekTo(cmSkip)}
        >
          {t('player.skipCm')}
          <SkipForward className="size-4 fill-current" />
        </button>
      )}
      {notice && (
        <p className="pointer-events-none absolute top-12 left-1/2 m-0 max-w-[min(24rem,70%)] -translate-x-1/2 rounded bg-black/80 px-2 py-1 text-sm">
          {notice}
        </p>
      )}
      <div
        className={cn(
          'absolute inset-x-0 bottom-0 bg-linear-to-t from-black/80 via-black/40 to-transparent px-3 pt-8 pb-2',
          hiddenClass,
        )}
      >
        <SeekBarView bar={bar} disabled={controlsDisabled} onActivity={show} />
        <div className="mt-1 flex items-center gap-1">
          {/* 再生・一時停止は中央の大きなボタンで行う（狭いスマホの画面で、時間と音量を出す幅を空ける） */}
          <VolumeControl
            level={level}
            muted={settings.muted ?? false}
            expanded
            disabled={disabled}
            onMute={toggleMute}
            onChange={(v) => {
              setVolume(v);
              show();
            }}
            onCommit={commitVolume}
          />
          {transport && wall !== undefined && (
            <div className="ml-1 flex min-w-0 items-center gap-2 text-sm">
              {live && <LiveButton atLive={atLive} disabled={disabled} onLive={goLive} />}
              {!atLive && (
                <span className={cn('shrink-0 tabular-nums', !live && 'ml-1')}>
                  {transportLabel(transport, wall, live, programStart)}
                </span>
              )}
            </div>
          )}
          <span className="flex-1" />
          <IconButton
            label={settings.captions ? t('player.captions.hide') : t('player.captions.show')}
            title={withShortcut(
              settings.captions ? t('player.captions.hide') : t('player.captions.show'),
              bindings,
              'captions',
            )}
            pressed={settings.captions ?? false}
            disabled={disabled}
            onClick={() => !disabled && send({ captions: !settings.captions })}
          >
            {settings.captions ? (
              <Captions className="size-5" />
            ) : (
              <CaptionsOff className="size-5" />
            )}
          </IconButton>
          <IconButton
            label={settings.comments ? t('comments.hide') : t('comments.show')}
            title={withShortcut(
              settings.comments ? t('comments.hide') : t('comments.show'),
              bindings,
              'comments',
            )}
            pressed={settings.comments ?? false}
            disabled={disabled}
            onClick={() => !disabled && send({ comments: !settings.comments })}
          >
            {settings.comments ? (
              <MessageSquareText className="size-5" />
            ) : (
              <MessageSquareOff className="size-5" />
            )}
          </IconButton>
          {(cmDetection || audio || quality) && (
            // メニューは操作部の枠（右端）に合わせて出すので、ここでは位置の基準を作らない
            <div>
              <IconButton
                label={t('player.settings')}
                pressed={menuOpen}
                onClick={() => setMenuOpen((open) => !open)}
              >
                <Settings className={cn('size-5 transition-transform', menuOpen && 'rotate-45')} />
              </IconButton>
              {menuOpen && (
                <SettingsMenu
                  audio={audio}
                  quality={quality}
                  speed={undefined}
                  clock={undefined}
                  cmDetection={cmDetection}
                  onClose={() => setMenuOpen(false)}
                />
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
