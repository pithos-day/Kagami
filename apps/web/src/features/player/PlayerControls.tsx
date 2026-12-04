import { cn } from 'cn';
import {
  Captions,
  CaptionsOff,
  Maximize,
  MessageSquareOff,
  MessageSquareText,
  Minimize,
  Pause,
  Play,
  Settings,
  Volume1,
  Volume2,
  VolumeX,
} from 'lucide-react';
import {
  type ReactNode,
  type PointerEvent as ReactPointerEvent,
  type RefObject,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import { formatTime } from '../../lib/time.ts';
import {
  COMMENT_DELAY_LIMIT,
  clampDelay,
  setCommentAppearance,
  useCommentAppearance,
} from '../jikkyo/commentStyle.ts';
import { isFullscreen, toggleFullscreen } from './fullscreen.ts';
import type { Media } from './HlsVideo.tsx';
import type { AudioTrack } from './session.ts';
import {
  availableRanges,
  chaseWallTime,
  LIVE_EDGE_MS,
  type LiveProgram,
  type LiveRecording,
  type LiveSeek,
  liveBarRange,
  programAt,
  programBoundaries,
  type Range,
  resolveLiveSeek,
  type Timed,
  wallTimeAt,
} from './timeline.ts';
import { useFragments } from './useFragments.ts';

/**
 * 再生バーの時間軸。
 * - live: 放送中の番組の開始〜終わり（放送時刻）。見た区間だけ巻き戻せる。番組の開始より前にも戻れるなら
 *   （3 時間前まで）バーを左へ伸ばし、番組の切れ目に印を付けて、そこはマイナスの時間で出す。
 *   録画中なら recording を渡し、見ていない区間も録画から再生できる（録画から再生しているときは recording.offset がある）
 * - recorded: 録画の先頭からの秒。変換は offset 秒から始まっているので、変換済みより先は onSeek で変換し直す
 * - file: video の長さそのまま（エンコード済みの mp4）
 */
export type Timeline =
  | {
      kind: 'live';
      programStart?: number;
      programEnd?: number;
      /** 番組の開始より前の番組（切れ目の印と、時刻の横に出す番組名に使う） */
      programs?: readonly LiveProgram[];
      recording?: LiveRecording & {
        /** 録画の position 秒から再生する */
        onSeek: (position: number) => void;
        /** 録画からの再生をやめてライブに戻る */
        onLive: () => void;
      };
    }
  | { kind: 'recorded'; duration: number; offset: number; onSeek: (position: number) => void }
  | { kind: 'file' };

type Props = {
  media: Media;
  timeline: Timeline;
  /** 全画面にする枠（字幕の canvas と操作部ごと全画面にする） */
  fullscreenTarget: RefObject<HTMLElement | null>;
  captions?: { value: boolean; onChange: (value: boolean) => void };
  /** 実況コメント。流せないときは disabledReason に理由を入れる（ボタンは押せなくなる） */
  comments?: {
    value: boolean;
    onChange: (value: boolean) => void;
    label?: string;
    disabledReason?: string;
  };
  audio?: { value: AudioTrack; onChange: (value: AudioTrack) => void };
  quality?: { names: string[]; value: string; onChange: (value: string) => void };
  /** 再生バーの上に出す勢いのグラフ（再生バーを等分した区間ごとの 0〜1） */
  heatmap?: readonly number[];
};

/** 操作がなければこの時間で操作部を隠す（再生中だけ） */
const HIDE_MS = 2500;
/** iPhone の全画面を閉じたとき、これ以内に止まっていたら閉じたことによる一時停止とみなす */
const RESUME_WINDOW_MS = 1000;

/** YouTube のように映像に重ねる操作部。再生バーに字幕・音声・画質・全画面をまとめる */
export const PlayerControls = ({
  media,
  timeline,
  fullscreenTarget,
  captions,
  comments,
  audio,
  quality,
  heatmap,
}: Props) => {
  const { video, hls } = media;
  // 副音声を別のファイルで鳴らしているときは、音量とミュートをそちらに効かせる
  const sound = media.sound ?? video;
  const playback = usePlayback(video, sound);
  const fragments = useFragments(hls);
  // コメントを流しているときだけ、設定にずらす秒数を出す
  const commentsOn = comments?.value === true && comments.disabledReason === undefined;
  const [visible, setVisible] = useState(true);
  const [menuOpen, setMenuOpen] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  // 押せないボタンを押したときの理由（タッチでは title が見えないので、しばらく映像の上に出す）
  const [notice, setNotice] = useState<string>();
  const noticeTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const flash = (message: string) => {
    setNotice(message);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(undefined), 3000);
  };
  useEffect(() => () => clearTimeout(noticeTimer.current), []);
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const rootRef = useRef<HTMLDivElement>(null);
  const tapAreaRef = useRef<HTMLButtonElement>(null);
  const lastPointer = useRef('mouse');

  const show = useCallback(() => {
    setVisible(true);
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => {
      if (!video.paused) setVisible(false);
    }, HIDE_MS);
  }, [video]);
  const hide = () => {
    clearTimeout(hideTimer.current);
    setVisible(false);
  };
  useEffect(() => () => clearTimeout(hideTimer.current), []);
  useEffect(() => {
    if (playback.paused) setVisible(true);
    else show();
  }, [playback.paused, show]);

  useEffect(() => {
    const update = () => setFullscreen(isFullscreen());
    document.addEventListener('fullscreenchange', update);
    document.addEventListener('webkitfullscreenchange', update);
    return () => {
      document.removeEventListener('fullscreenchange', update);
      document.removeEventListener('webkitfullscreenchange', update);
    };
  }, []);

  // iPhone の video の全画面は、閉じると勝手に一時停止する。
  // 閉じたのと前後して止まったら、それは閉じたことによる一時停止なので再生し直す
  // （pause と webkitendfullscreen のどちらが先に来ても効くようにする）
  useEffect(() => {
    let pausedAt = Number.NEGATIVE_INFINITY;
    let endedAt = Number.NEGATIVE_INFINITY;
    const resume = () => void video.play().catch(() => {});
    const onPause = () => {
      pausedAt = performance.now();
      if (pausedAt - endedAt < RESUME_WINDOW_MS) resume();
    };
    const onEnd = () => {
      endedAt = performance.now();
      if (video.paused && endedAt - pausedAt < RESUME_WINDOW_MS) resume();
    };
    video.addEventListener('pause', onPause);
    video.addEventListener('webkitendfullscreen', onEnd);
    return () => {
      video.removeEventListener('pause', onPause);
      video.removeEventListener('webkitendfullscreen', onEnd);
    };
  }, [video]);

  // 録画から再生していて録画が終わったら（番組が終わった）、ライブに戻る
  const onRecordingEnd = timeline.kind === 'live' ? timeline.recording?.onLive : undefined;
  const chasing = timeline.kind === 'live' && timeline.recording?.offset !== undefined;
  useEffect(() => {
    if (!chasing || !onRecordingEnd) return;
    video.addEventListener('ended', onRecordingEnd);
    return () => video.removeEventListener('ended', onRecordingEnd);
  }, [video, chasing, onRecordingEnd]);

  const togglePlay = () => {
    if (video.paused) void video.play().catch(() => {});
    else video.pause();
  };
  const toggleMute = () => {
    sound.muted = !sound.muted;
    if (!sound.muted && sound.volume === 0) sound.volume = 0.5;
  };
  const goFullscreen = () => {
    if (fullscreenTarget.current) toggleFullscreen(fullscreenTarget.current);
  };

  const seekBy = (seconds: number) => {
    if (timeline.kind === 'recorded') {
      seekRecorded(video, timeline, timeline.offset + video.currentTime + seconds);
      return;
    }
    // ライブで受信していない区間へ戻るときと、録画から再生しているときは放送時刻で動く
    // （受信した区間どうしの間は、つながった再生位置のまま飛び越える）
    if (timeline.kind === 'live' && timeline.recording) {
      const wall = liveWallTime(video, fragments, timeline);
      const target =
        wall === undefined
          ? undefined
          : resolveLiveSeek({
              wall: Math.min(wall + seconds * 1000, Date.now()),
              now: Date.now(),
              fragments,
              seekableEnd: seekableEnd(video),
              recording: timeline.recording,
            });
      if (target && (timeline.recording.offset !== undefined || target.kind === 'recording')) {
        applyLiveSeek(video, timeline, target);
        return;
      }
    }
    const end = seekableEnd(video);
    video.currentTime = Math.max(seekableStart(video), Math.min(end, video.currentTime + seconds));
  };

  // キーボード操作（プレイヤーにフォーカスがあるとき）
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.target instanceof HTMLInputElement || e.target instanceof HTMLSelectElement) return;
    // 設定のスライダーは矢印キーで動かすので、シークにしない
    if (e.target instanceof HTMLElement && e.target.closest('[role="slider"]')) return;
    const keys: [string, () => void][] = [
      [' ', togglePlay],
      ['k', togglePlay],
      ['m', toggleMute],
      ['f', goFullscreen],
      ['c', () => captions?.onChange(!captions.value)],
      [
        'd',
        () => {
          if (comments && !comments.disabledReason) comments.onChange(!comments.value);
        },
      ],
      ['ArrowLeft', () => seekBy(-10)],
      ['ArrowRight', () => seekBy(10)],
    ];
    const action = keys.find(([key]) => key === e.key)?.[1];
    if (!action) return;
    e.preventDefault();
    action();
    show();
  };

  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: 映像の上の操作はキーボードでも同じことができる
    <div
      ref={rootRef}
      // biome-ignore lint/a11y/noNoninteractiveTabindex: キーボード操作を受けるためにフォーカスできるようにする
      tabIndex={0}
      className={cn(
        'absolute inset-0 flex flex-col justify-end outline-none select-none',
        !visible && !menuOpen && 'cursor-none',
      )}
      // タッチでは指が少し動いただけでも pointermove が来るので、操作部を出すのはマウスのときだけにする
      onPointerMove={(e) => {
        if (e.pointerType === 'mouse') show();
      }}
      onPointerDown={(e) => {
        // 操作部のボタンなどに触れている間は隠さない
        if (e.pointerType !== 'mouse' && e.target !== tapAreaRef.current) show();
      }}
      onKeyDown={onKeyDown}
    >
      {/*
       * 映像の部分。マウスでは押すと再生・一時停止する。
       * タッチでは再生・一時停止はせず、操作部が隠れていれば出し、出ていれば隠すだけにする
       */}
      <button
        ref={tapAreaRef}
        type="button"
        aria-label={playback.paused ? '再生' : '一時停止'}
        className="flex-1 cursor-[inherit] border-0 bg-transparent p-0"
        onPointerDown={(e) => {
          // click の pointerType は Safari では入らないことがあるので、押したときに覚えておく
          lastPointer.current = e.pointerType;
        }}
        onClick={() => {
          const pointer = lastPointer.current;
          lastPointer.current = 'mouse';
          if (menuOpen) return setMenuOpen(false);
          if (pointer === 'mouse') {
            togglePlay();
            return show();
          }
          if (visible) hide();
          else show();
        }}
        onDoubleClick={goFullscreen}
      />

      {/* タッチの画面では、操作部を出したときに中央へ大きな再生・一時停止ボタンを出す */}
      <button
        type="button"
        aria-label={playback.paused ? '再生' : '一時停止'}
        className={cn(
          'absolute top-1/2 left-1/2 hidden size-16 -translate-1/2 items-center justify-center rounded-full border-0 bg-black/50 p-0 text-white transition-opacity duration-200 pointer-coarse:flex',
          visible || menuOpen ? 'opacity-100' : 'pointer-events-none opacity-0',
        )}
        onClick={() => {
          togglePlay();
          show();
        }}
      >
        {playback.paused ? (
          <Play className="size-8 translate-x-0.5 fill-current" />
        ) : (
          <Pause className="size-8 fill-current" />
        )}
      </button>

      <div
        className={cn(
          'relative bg-linear-to-t from-black/80 via-black/40 to-transparent px-3 pt-8 pb-2 text-white transition-opacity duration-200',
          visible || menuOpen ? 'opacity-100' : 'pointer-events-none opacity-0',
        )}
      >
        {notice && (
          <p className="absolute right-3 bottom-full mb-2 max-w-[min(24rem,calc(100%-1.5rem))] rounded bg-black/80 px-2 py-1 text-sm">
            {notice}
          </p>
        )}
        <SeekBar video={video} hls={hls} timeline={timeline} heatmap={heatmap} onActivity={show} />
        <div className="mt-1 flex items-center gap-1">
          <IconButton label={playback.paused ? '再生' : '一時停止'} onClick={togglePlay}>
            {playback.paused ? <Play className="size-5" /> : <Pause className="size-5" />}
          </IconButton>
          <Volume
            sound={sound}
            muted={playback.muted}
            volume={playback.volume}
            onMute={toggleMute}
          />
          <TimeLabel video={video} hls={hls} timeline={timeline} />
          <span className="flex-1" />
          {captions && (
            <IconButton
              label={captions.value ? '字幕を消す' : '字幕を出す'}
              pressed={captions.value}
              onClick={() => captions.onChange(!captions.value)}
            >
              {captions.value ? (
                <Captions className="size-5" />
              ) : (
                <CaptionsOff className="size-5" />
              )}
            </IconButton>
          )}
          {comments && (
            <IconButton
              label={
                comments.disabledReason ??
                (comments.value ? t('comments.hide') : t('comments.show'))
              }
              title={
                comments.disabledReason ??
                [comments.value ? t('comments.hide') : t('comments.show'), comments.label]
                  .filter(Boolean)
                  .join('\n')
              }
              pressed={comments.disabledReason ? undefined : comments.value}
              disabled={comments.disabledReason !== undefined}
              onClick={() => {
                if (comments.disabledReason) flash(comments.disabledReason);
                else comments.onChange(!comments.value);
              }}
            >
              {comments.value && !comments.disabledReason ? (
                <MessageSquareText className="size-5" />
              ) : (
                <MessageSquareOff className="size-5" />
              )}
            </IconButton>
          )}
          {(audio || quality || commentsOn) && (
            <div className="relative">
              <IconButton
                label="設定"
                pressed={menuOpen}
                onClick={() => setMenuOpen((open) => !open)}
              >
                <Settings className={cn('size-5 transition-transform', menuOpen && 'rotate-45')} />
              </IconButton>
              {menuOpen && (
                <SettingsMenu
                  audio={audio}
                  quality={quality}
                  commentDelay={commentsOn}
                  onClose={() => setMenuOpen(false)}
                />
              )}
            </div>
          )}
          <IconButton label={fullscreen ? '全画面を終了' : '全画面'} onClick={goFullscreen}>
            {fullscreen ? <Minimize className="size-5" /> : <Maximize className="size-5" />}
          </IconButton>
        </div>
      </div>
    </div>
  );
};

const IconButton = ({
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

/** video の状態のうち、操作部の表示に使うもの。音量とミュートは音を出している要素（sound）から読む */
const usePlayback = (video: HTMLVideoElement, sound: HTMLMediaElement) => {
  const read = () => ({ paused: video.paused, muted: sound.muted, volume: sound.volume });
  const [state, setState] = useState(read);
  // biome-ignore lint/correctness/useExhaustiveDependencies: video と sound が変わったときだけ付け直す
  useEffect(() => {
    const update = () => setState(read());
    const events = ['play', 'pause', 'volumechange', 'loadedmetadata'];
    for (const name of events) video.addEventListener(name, update);
    sound.addEventListener('volumechange', update);
    update();
    return () => {
      for (const name of events) video.removeEventListener(name, update);
      sound.removeEventListener('volumechange', update);
    };
  }, [video, sound]);
  return state;
};

/** 再生位置の表示を定期的に更新する（timeupdate は 250ms ごとくらい） */
const useTick = (video: HTMLVideoElement, ms = 500) => {
  const [, setTick] = useState(0);
  useEffect(() => {
    const id = setInterval(() => setTick((n) => n + 1), ms);
    const update = () => setTick((n) => n + 1);
    video.addEventListener('seeked', update);
    return () => {
      clearInterval(id);
      video.removeEventListener('seeked', update);
    };
  }, [video, ms]);
};

type LiveTimeline = Extract<Timeline, { kind: 'live' }>;

/** ライブ視聴の再生位置の放送時刻。録画から再生しているときは録画の位置から求める */
const liveWallTime = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: LiveTimeline,
) => {
  const recording = timeline.recording;
  if (recording?.offset !== undefined) {
    return chaseWallTime({ from: recording.from, offset: recording.offset }, video.currentTime);
  }
  return wallTimeAt(fragments, video.currentTime);
};

/** ライブ視聴で放送時刻 wall へ動く。受信していない区間は録画から再生する */
const seekLive = (
  video: HTMLVideoElement,
  fragments: readonly Timed[],
  timeline: LiveTimeline,
  wall: number,
) => {
  const target = resolveLiveSeek({
    wall: Math.min(wall, Date.now()),
    now: Date.now(),
    fragments,
    seekableEnd: seekableEnd(video),
    recording: timeline.recording,
  });
  if (target) applyLiveSeek(video, timeline, target);
};

const applyLiveSeek = (video: HTMLVideoElement, timeline: LiveTimeline, target: LiveSeek) => {
  if (target.kind === 'media') video.currentTime = Math.max(seekableStart(video), target.time);
  else if (target.kind === 'recording') timeline.recording?.onSeek(target.position);
  else timeline.recording?.onLive();
};

const seekableStart = (video: HTMLVideoElement) =>
  video.seekable.length > 0 ? video.seekable.start(0) : 0;
const seekableEnd = (video: HTMLVideoElement) =>
  video.seekable.length > 0 ? video.seekable.end(video.seekable.length - 1) : video.duration || 0;

/** 録画のシーク。変換済みの範囲なら video の中で動き、それより先は変換し直す */
const seekRecorded = (
  video: HTMLVideoElement,
  timeline: Extract<Timeline, { kind: 'recorded' }>,
  position: number,
) => {
  const target = Math.max(0, Math.min(timeline.duration, position));
  const local = target - timeline.offset;
  if (local >= 0 && local <= seekableEnd(video) - 1) video.currentTime = local;
  else timeline.onSeek(target);
};

type Bar = {
  /** 0〜1 */
  position: number;
  /** 再生済み（赤）の終わり */
  played: number;
  /** 再生できる範囲（白） */
  ranges: { from: number; to: number }[];
  /** これより右は未来（ライブ） */
  limit: number;
  /** 番組の切れ目（0〜1） */
  marks?: number[];
  /** 0〜1 の位置へ動く */
  seek: (ratio: number) => void;
  /** 0〜1 の位置の時刻の表示 */
  label: (ratio: number) => string;
};

const clamp01 = (n: number) => Math.max(0, Math.min(1, n));
const truncate = (s: string, max: number) => (s.length > max ? `${s.slice(0, max)}…` : s);

const useBar = (
  video: HTMLVideoElement,
  hls: Media['hls'],
  timeline: Timeline,
): Bar | undefined => {
  useTick(video);
  const fragments = useFragments(hls);

  if (timeline.kind === 'live') {
    if (!hls) return undefined;
    const { programStart, programEnd, recording } = timeline;
    const programs = timeline.programs ?? [];
    const now = liveWallTime(video, fragments, timeline);
    // 録画から再生しているときは、受信した区間ではなく録画の全体から選ぶ
    const received: Range[] = recording?.offset !== undefined ? [] : availableRanges(fragments);
    const available = recording
      ? [...received, { from: recording.from, to: Date.now() }]
      : received;
    const range = liveBarRange({
      programStart,
      programEnd,
      earliest: available.length > 0 ? Math.min(...available.map((r) => r.from)) : undefined,
      now: Date.now(),
    });
    const start = range.from;
    const span = range.to - range.from;
    const ratio = (wall: number) => clamp01((wall - start) / span);
    const ranges = available.map((r) => ({ from: ratio(r.from), to: ratio(r.to) }));
    const position = now !== undefined ? ratio(now) : 1;
    return {
      position,
      played: position,
      ranges,
      limit: ratio(Date.now()),
      // 伸ばした部分の番組の切れ目と、放送中の番組の開始
      marks: programBoundaries(programs, start, range.to)
        .filter((at) => programStart === undefined || at <= programStart)
        .map(ratio),
      seek: (r) => seekLive(video, fragments, timeline, start + r * span),
      label: (r) => {
        const wall = start + r * span;
        // 放送中の番組の中はいままで通りの時刻。それより前は番組の開始からさかのぼった時間と、そのときの番組名
        if (programStart === undefined || wall >= programStart) return formatClock(wall);
        const before = `-${formatDuration((programStart - wall) / 1000)}`;
        const name = programAt(programs, wall)?.name;
        return name ? `${before} ${truncate(name, 24)}` : before;
      },
    };
  }

  if (timeline.kind === 'recorded') {
    const { duration, offset } = timeline;
    if (!duration) return undefined;
    const position = clamp01((offset + video.currentTime) / duration);
    return {
      position,
      played: position,
      // 録画はどこへでも動ける（変換済みでないところは変換し直す）ので、全体を再生できる範囲にする
      ranges: [{ from: 0, to: 1 }],
      limit: 1,
      seek: (r) => seekRecorded(video, timeline, r * duration),
      label: (r) => formatDuration(r * duration),
    };
  }

  const duration = video.duration;
  if (!Number.isFinite(duration) || duration <= 0) return undefined;
  return {
    position: video.currentTime / duration,
    played: video.currentTime / duration,
    // ファイルは Range で読めるのでどこへでも動ける。読み込み済みの範囲だけにすると、
    // シークした先より左が再生済みの色にならない
    ranges: [{ from: 0, to: 1 }],
    limit: 1,
    seek: (r) => {
      video.currentTime = r * duration;
    },
    label: (r) => formatDuration(r * duration),
  };
};

const SeekBar = ({
  video,
  hls,
  timeline,
  heatmap,
  onActivity,
}: {
  video: HTMLVideoElement;
  hls: Media['hls'];
  timeline: Timeline;
  heatmap?: readonly number[];
  onActivity: () => void;
}) => {
  const bar = useBar(video, hls, timeline);
  const ref = useRef<HTMLDivElement>(null);
  const [hover, setHover] = useState<number>();
  const [drag, setDrag] = useState<number>();
  // pointerup はドラッグの開始と同じ描画の間に来ることがあるので、state ではなく ref で見る
  const dragging = useRef(false);

  if (!bar) return <div className="h-4" />;

  const ratioOf = (e: ReactPointerEvent) => {
    const rect = ref.current?.getBoundingClientRect();
    if (!rect) return 0;
    return Math.min(bar.limit, clamp01((e.clientX - rect.left) / rect.width));
  };
  const position = drag ?? bar.position;
  const shown = drag ?? hover;

  return (
    <div
      ref={ref}
      role="slider"
      tabIndex={-1}
      aria-label="再生位置"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(position * 100)}
      aria-valuetext={bar.label(position)}
      className="group relative flex h-4 cursor-pointer touch-none items-center"
      onPointerDown={(e) => {
        try {
          e.currentTarget.setPointerCapture(e.pointerId);
        } catch {
          // 取れなくてもバーの上なら動かせる
        }
        dragging.current = true;
        setDrag(ratioOf(e));
        onActivity();
      }}
      onPointerMove={(e) => {
        const r = ratioOf(e);
        setHover(r);
        if (dragging.current) setDrag(r);
        onActivity();
      }}
      onPointerUp={(e) => {
        if (dragging.current) bar.seek(ratioOf(e));
        dragging.current = false;
        setDrag(undefined);
      }}
      onPointerLeave={() => setHover(undefined)}
    >
      {heatmap && <Heatmap values={heatmap} />}
      <div className="relative h-1 w-full rounded-full bg-white/20 transition-[height] group-hover:h-1.5">
        {/* まだ放送していない部分 */}
        <div
          className="absolute inset-y-0 right-0 rounded-r-full bg-black/40"
          style={{ left: `${bar.limit * 100}%` }}
        />
        {/* 再生できる区間（ライブでは見た区間） */}
        {bar.ranges.map((r) => (
          <div
            key={`${r.from}`}
            className="absolute inset-y-0 bg-white/50"
            style={{ left: `${r.from * 100}%`, width: `${Math.max(0, r.to - r.from) * 100}%` }}
          />
        ))}
        {/* 番組の切れ目 */}
        {bar.marks?.map((m) => (
          <div
            key={`mark:${m}`}
            className="absolute -inset-y-0.5 z-[1] w-0.5 -translate-x-1/2 bg-white/80"
            style={{ left: `${m * 100}%` }}
          />
        ))}
        {/* 再生済み。再生できる区間の中だけテーマの色にする */}
        {bar.ranges.map((r) => {
          const to = Math.min(r.to, bar.played);
          if (to <= r.from) return null;
          return (
            <div
              key={`played:${r.from}`}
              className="absolute inset-y-0 bg-primary"
              style={{ left: `${r.from * 100}%`, width: `${(to - r.from) * 100}%` }}
            />
          );
        })}
      </div>
      <div
        className="absolute size-3 -translate-x-1/2 rounded-full bg-primary transition-transform group-hover:scale-125"
        style={{ left: `${position * 100}%` }}
      />
      {shown !== undefined && (
        <div
          className="pointer-events-none absolute bottom-5 -translate-x-1/2 rounded bg-black/80 px-1.5 py-0.5 text-xs whitespace-nowrap"
          style={{ left: `${shown * 100}%` }}
        >
          {bar.label(shown)}
        </div>
      )}
    </div>
  );
};

const Volume = ({
  sound,
  muted,
  volume,
  onMute,
}: {
  sound: HTMLMediaElement;
  muted: boolean;
  volume: number;
  onMute: () => void;
}) => {
  const level = muted ? 0 : volume;
  return (
    <div className="group/volume flex items-center">
      <IconButton label={muted ? 'ミュート解除' : 'ミュート'} onClick={onMute}>
        {level === 0 ? (
          <VolumeX className="size-5" />
        ) : level < 0.5 ? (
          <Volume1 className="size-5" />
        ) : (
          <Volume2 className="size-5" />
        )}
      </IconButton>
      <input
        type="range"
        min={0}
        max={1}
        step={0.05}
        value={level}
        aria-label="音量"
        className="w-0 accent-white opacity-0 transition-all group-hover/volume:w-20 group-hover/volume:opacity-100 focus-visible:w-20 focus-visible:opacity-100"
        onChange={(e) => {
          sound.volume = Number(e.target.value);
          sound.muted = sound.volume === 0;
        }}
      />
    </div>
  );
};

const TimeLabel = ({
  video,
  hls,
  timeline,
}: {
  video: HTMLVideoElement;
  hls: Media['hls'];
  timeline: Timeline;
}) => {
  useTick(video);
  const fragments = useFragments(hls);

  if (timeline.kind === 'live') {
    const at = liveWallTime(video, fragments, timeline);
    const edge = hls?.liveSyncPosition ?? seekableEnd(video);
    // 録画から再生しているときは、ライブに戻れるようにいつも押せるようにする
    const onLive = timeline.recording?.offset !== undefined ? timeline.recording.onLive : undefined;
    const atEdge =
      !onLive &&
      (at === undefined || Date.now() - at < LIVE_EDGE_MS || video.currentTime >= edge - 3);
    return (
      <div className="ml-1 flex items-center gap-2 text-sm">
        <button
          type="button"
          className={cn(
            'flex items-center gap-1.5 rounded-full border-0 bg-transparent px-2 py-1 text-sm',
            atEdge ? 'text-white' : 'text-white/70 hover:bg-white/15',
          )}
          disabled={atEdge}
          onClick={() => {
            if (onLive) onLive();
            else video.currentTime = edge;
          }}
        >
          <span className={cn('size-2 rounded-full', atEdge ? 'bg-red-600' : 'bg-white/50')} />
          {atEdge ? 'ライブ' : 'ライブに戻る'}
        </button>
        {at !== undefined && !atEdge && <span className="tabular-nums">{formatClock(at)}</span>}
      </div>
    );
  }

  const offset = timeline.kind === 'recorded' ? timeline.offset : 0;
  const duration = timeline.kind === 'recorded' ? timeline.duration : video.duration;
  return (
    <span className="ml-2 text-sm tabular-nums">
      {formatDuration(offset + video.currentTime)}
      {Number.isFinite(duration) && duration > 0 && ` / ${formatDuration(duration)}`}
    </span>
  );
};

const SettingsMenu = ({
  audio,
  quality,
  commentDelay,
  onClose,
}: {
  audio: Props['audio'];
  quality: Props['quality'];
  commentDelay: boolean;
  onClose: () => void;
}) => (
  <div className="absolute right-0 bottom-11 z-10 w-64 rounded-lg bg-black/90 p-2 text-sm shadow-lg">
    {commentDelay && <CommentDelaySetting />}
    {audio && (
      <MenuGroup title="音声">
        {(
          [
            ['main', '主音声'],
            ['sub', '副音声'],
          ] as const
        ).map(([value, label]) => (
          <MenuItem
            key={value}
            selected={audio.value === value}
            onClick={() => {
              audio.onChange(value);
              onClose();
            }}
          >
            {label}
          </MenuItem>
        ))}
      </MenuGroup>
    )}
    {quality && (
      <MenuGroup title="画質">
        {quality.names.map((name) => (
          <MenuItem
            key={name}
            selected={quality.value === name}
            onClick={() => {
              quality.onChange(name);
              onClose();
            }}
          >
            {name}
          </MenuItem>
        ))}
      </MenuGroup>
    )}
  </div>
);

/** 実況コメントを映像からずらす秒数。スライダーと数値のどちらでも変えられる */
const CommentDelaySetting = () => {
  const { delay } = useCommentAppearance();
  // 入力中の文字（「-」だけのような途中の状態も持てるように、確定した値とは別に持つ）
  const [draft, setDraft] = useState<string>();
  const setDelay = (value: number) => setCommentAppearance({ delay: clampDelay(value) });
  return (
    <MenuGroup title={t('player.commentDelay')}>
      <div className="flex items-center gap-2 px-2 py-1">
        <Slider
          aria-label={t('player.commentDelay')}
          className="flex-1"
          min={-COMMENT_DELAY_LIMIT}
          max={COMMENT_DELAY_LIMIT}
          step={0.5}
          value={[delay]}
          onValueChange={([value]) => {
            setDraft(undefined);
            setDelay(value);
          }}
        />
        <input
          type="number"
          inputMode="decimal"
          aria-label={t('player.commentDelay.seconds')}
          className="w-14 rounded border border-white/30 bg-transparent px-1 py-0.5 text-right text-white tabular-nums"
          min={-COMMENT_DELAY_LIMIT}
          max={COMMENT_DELAY_LIMIT}
          step={0.5}
          value={draft ?? String(delay)}
          onChange={(e) => {
            setDraft(e.target.value);
            const value = e.target.valueAsNumber;
            if (Number.isFinite(value)) setDelay(value);
          }}
          onBlur={() => setDraft(undefined)}
        />
        <span className="text-white/70">{t('player.commentDelay.unit')}</span>
      </div>
      <p className="m-0 flex items-center justify-between px-2 text-xs text-white/60">
        {t('player.commentDelay.hint')}
        {delay !== 0 && (
          <button
            type="button"
            className="shrink-0 rounded border-0 bg-transparent px-1 py-0.5 text-xs whitespace-nowrap text-white underline hover:bg-white/15"
            onClick={() => {
              setDraft(undefined);
              setDelay(0);
            }}
          >
            {t('player.commentDelay.reset')}
          </button>
        )}
      </p>
    </MenuGroup>
  );
};

const MenuGroup = ({ title, children }: { title: string; children: ReactNode }) => (
  <div className="py-1">
    <p className="m-0 px-2 pb-1 text-xs text-white/60">{title}</p>
    {children}
  </div>
);

const MenuItem = ({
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
    className="flex w-full items-center justify-between rounded border-0 bg-transparent px-2 py-1.5 text-left text-white hover:bg-white/15"
    onClick={onClick}
  >
    {children}
    {selected && <span aria-hidden>✓</span>}
  </button>
);

/** YouTube の「よく再生されている部分」のような山のグラフ。再生バーのすぐ上に重ねる */
const Heatmap = ({ values }: { values: readonly number[] }) => {
  const n = values.length;
  // 0〜1000 × 0〜100 の座標で、区間の真ん中を通る折れ線の下を塗る
  const points = values.map((v, i) => `${((i + 0.5) / n) * 1000},${100 - v * 90}`);
  const d = `M0,100 L0,${100 - values[0] * 90} L${points.join(' L')} L1000,${100 - values[n - 1] * 90} L1000,100 Z`;
  return (
    <svg
      aria-hidden
      viewBox="0 0 1000 100"
      preserveAspectRatio="none"
      className="pointer-events-none absolute inset-x-0 bottom-2.5 h-8 w-full"
    >
      <path d={d} className="fill-white/25" />
    </svg>
  );
};

const pad = (n: number) => String(n).padStart(2, '0');

/** 放送時刻（時:分:秒） */
const formatClock = (ms: number) => {
  const d = new Date(ms);
  return `${formatTime(ms)}:${pad(d.getSeconds())}`;
};

/** 先頭からの時間（時:分:秒） */
const formatDuration = (seconds: number) => {
  const s = Math.max(0, Math.floor(seconds));
  return `${Math.floor(s / 3600)}:${pad(Math.floor((s % 3600) / 60))}:${pad(s % 60)}`;
};
