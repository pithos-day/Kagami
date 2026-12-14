import { cn } from 'cn';
import {
  Camera,
  Captions,
  CaptionsOff,
  Maximize,
  MessageSquareOff,
  MessageSquareText,
  Minimize,
  Pause,
  PictureInPicture2,
  Play,
  RotateCcw,
  RotateCw,
  Scissors,
  Settings,
  SkipForward,
  Volume1,
  Volume2,
  VolumeX,
} from 'lucide-react';
import {
  type ReactNode,
  type RefObject,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { HistoryTarget } from '../../api/kagami/history.ts';
import { t } from '../../i18n/index.ts';
import type { Span } from '../../lib/cmDetect.ts';
import {
  type CmEffect,
  cmFactors,
  cmSkipTarget,
  createCmAutoSkip,
  isInCm,
  ScaledVolume,
} from '../../lib/cmEffect.ts';
import { applyPlayerVolume, savePlayerVolume } from '../../lib/playerVolume.ts';
import { useElementHeight } from '../../lib/useElementHeight.ts';
import { useWatchHistory } from '../history/useWatchHistory.ts';
import { BroadcastClock } from './BroadcastClock.tsx';
import { isFullscreen, toggleFullscreen } from './fullscreen.ts';
import type { Media } from './HlsVideo.tsx';
import { usePip } from './pip.tsx';
import {
  autoSkipCmSetting,
  beforeProgramSetting,
  clockSetting,
  cmEffectSetting,
  screenshotOverlaySetting,
  unrecordedSetting,
} from './playerPrefs.ts';
import type { LivePreview } from './preview.ts';
import { SeekBar } from './SeekBar.tsx';
import {
  type AudioSetting,
  type QualitySetting,
  SettingsMenu,
  type SpeedSetting,
} from './SettingsMenu.tsx';
import {
  captureFrame,
  clipboardImageUnavailable,
  copyImage,
  downloadImage,
  type ScreenshotOutcome,
  screenshotFileName,
  screenshotMessage,
} from './screenshot.ts';
import {
  applyLiveSeek,
  liveWallTime,
  seekableEnd,
  seekableStart,
  seekLive,
  seekRecorded,
} from './seek.ts';
import { TimeLabel } from './TimeLabel.tsx';
import {
  isAtLiveEdge,
  isPlayingRecording,
  type LiveProgram,
  type LiveRecording,
  type Range,
  resolveLiveSeekBy,
  wallTimeAt,
} from './timeline.ts';
import { useFragments } from './useFragments.ts';
import { type MediaInfo, useMediaSession } from './useMediaSession.ts';
import { screenshotClipboardEnabled } from './useScreenshotSetting.ts';
import { useTick } from './useTick.ts';
import { useWakeLock } from './useWakeLock.ts';

/**
 * 再生バーの時間軸。
 * - live: 放送中の番組の開始〜終わり（放送時刻）。見た区間だけ巻き戻せる。番組の開始より前にも戻れるなら
 *   （3 時間前まで）バーを左へ伸ばし、番組の切れ目に印を付けて、そこはマイナスの時間で出す。
 *   録画中なら recording を渡し、見ていない区間も録画から再生できる（録画から再生しているときは recording.offset がある）
 * - recorded: 録画の先頭からの秒。変換は offset 秒から始まっているので、変換済みより先は onSeek で変換し直す
 * - file: video の長さそのまま（エンコード済みの mp4）
 *
 * 時間の表示は番組の開始からの時間にする。録画では program に、ファイルのどこ（秒）から番組が始まるかと番組の長さを渡す。
 * 番組の開始より前（前の番組の終わりなど）はマイナスで出す
 */
export type Timeline =
  | {
      kind: 'live';
      programStart?: number;
      programEnd?: number;
      /** 番組の開始より前の番組（切れ目の印と、時刻の横に出す番組名に使う） */
      programs?: readonly LiveProgram[];
      /** 見た区間にカーソルを合わせたときの画像（いま見ているチャンネル・画質・音声） */
      preview?: LivePreview;
      recording?: LiveRecording & {
        /** 録画中のファイル。見ていない区間にカーソルを合わせたときの画像に使う */
        videoFileId?: number;
        /** 録画の position 秒から再生する */
        onSeek: (position: number) => void;
        /** 録画からの再生をやめてライブに戻る */
        onLive: () => void;
      };
    }
  | {
      kind: 'recorded';
      duration: number;
      offset: number;
      onSeek: (position: number) => void;
      program?: ProgramSpan;
      /** 録画ファイル。カーソルを合わせた位置の画像に使う */
      videoFileId?: number;
    }
  | {
      kind: 'file';
      program?: ProgramSpan;
      videoFileId?: number;
      /** 受信の途切れを黒で埋めた区間（ファイルの先頭からの秒）。再生バーでは再生できない色にする */
      gaps?: readonly Range[];
    };

/** 録画の中の番組。start はファイルの先頭から番組の開始までの秒（途中から録画したときはマイナス）、duration は番組の長さ（秒） */
export type ProgramSpan = { start: number; duration: number };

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
  audio?: AudioSetting;
  quality?: QualitySetting;
  /** 再生速度（録画だけ）。値は呼ぶ側で持つ（画質などを変えて操作部を作り直しても速度を保つ） */
  speed?: SpeedSetting;
  /** 録画で、再生位置 0 秒の放送時刻（Unix ミリ秒）。あれば放送当時の時計を出せる */
  broadcastStart?: number;
  /** OS のメディアの操作に出す番組名など */
  info?: MediaInfo;
  /** 視聴履歴に残す番組（しばらく再生したら記録する）。残さないときは渡さない */
  history?: HistoryTarget;
  /** 再生バーの上に出す勢いのグラフ（再生バーを等分した区間ごとの 0〜1） */
  heatmap?: readonly number[];
  /** 再生バーに黄色で出す CM の区間。単位は SeekBar の cm と同じ */
  cm?: readonly Span[];
  /** データ放送（ライブだけ）。出せないときは disabledReason に理由を入れる（ボタンは押せなくなる） */
  /**
   * データ放送が出ているあいだの、キーボードの操作。押したキーをデータ放送に渡したら true（そのキーはプレイヤーの操作に使わない）。
   * データ放送の出し入れは、プレイヤーの外のリモコンで行う
   */
  dataBroadcastKey?: (key: string, onButton: boolean) => boolean;
  /** クリップを作り始める。作れないときは disabledReason に理由を入れる（ボタンは押せなくなる） */
  /** onStart は始められないときにその理由を返す（その場の再生位置で決まるもの） */
  clip?: { onStart: () => string | undefined; disabledReason?: string };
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
  speed,
  broadcastStart,
  info,
  history,
  heatmap,
  cm,
  clip,
  dataBroadcastKey,
}: Props) => {
  const { video, hls } = media;
  // 副音声を別のファイルで鳴らしているときは、音量とミュートをそちらに効かせる
  const sound = media.sound ?? video;
  // 前に合わせた音量にする。画質や音声を変えると要素が作り直されるので、そのたびに付け直す
  useEffect(() => applyPlayerVolume(sound), [sound]);
  const playback = usePlayback(video, sound);
  const fragments = useFragments(hls);
  // CM の間の音量は倍率を掛けて下げるので、スライダーにはユーザーが選んだ音量を出す
  const scaled = useMemo(() => new ScaledVolume(sound), [sound]);
  const cmEffect = cmEffectSetting.use();
  /** 再生している位置（再生バーの CM の区間と同じ単位。ライブは放送時刻のミリ秒、録画はファイルの先頭からの秒） */
  const cmPosition = useRef<() => number | undefined>(() => undefined);
  cmPosition.current = () =>
    timeline.kind === 'live'
      ? liveWallTime(video, fragments, timeline)
      : timeline.kind === 'recorded'
        ? timeline.offset + video.currentTime
        : video.currentTime;
  useCmEffect(video, scaled, cm, cmEffect, cmPosition);
  /** CM の区間の 1 秒（ライブは放送時刻のミリ秒、録画は秒） */
  const cmSecond = timeline.kind === 'live' ? 1000 : 1;
  /**
   * 再生できるいちばん先（CM の区間と同じ単位）。
   * ライブは最新の位置（録画から再生しているときはいま）までで、最新を見ているときは飛べる先がない
   * （server は CM の区間をいまで切らず、CM の長さの分まで返すので、終わりがまだ来ていないことがある）
   */
  const cmReachableEnd = () => {
    if (timeline.kind === 'recorded') return timeline.duration;
    if (timeline.kind === 'file') return video.duration;
    if (atLiveEdge(video, hls, fragments, timeline)) return Number.NEGATIVE_INFINITY;
    if (isPlayingRecording(timeline.recording)) return Date.now();
    return (
      wallTimeAt(fragments, hls?.liveSyncPosition ?? seekableEnd(video)) ?? Number.NEGATIVE_INFINITY
    );
  };
  /** CM の区間の終わり to（CM の区間と同じ単位）へ飛ぶ */
  const skipCm = (to: number) => {
    if (timeline.kind === 'live') seekLive(video, fragments, timeline, to);
    else if (timeline.kind === 'recorded') seekRecorded(video, timeline, to);
    else video.currentTime = to;
  };
  // CM のスキップのボタンと知らせは、操作部が出ていればその上に、隠れていれば右下に出す
  const [controlsRef, controlsHeight] = useElementHeight();
  const pip = usePip();
  const clockOn = clockSetting.use();
  const beforeProgramOn = beforeProgramSetting.use();
  const unrecordedOn = unrecordedSetting.use();
  // 再生速度は、読み込み直しで戻らないよう既定の速度にも入れる
  const rate = speed?.value ?? 1;
  useEffect(() => {
    video.defaultPlaybackRate = rate;
    video.playbackRate = rate;
  }, [video, rate]);
  /** 録画の先頭からの再生位置（秒） */
  const position = () => (timeline.kind === 'recorded' ? timeline.offset : 0) + video.currentTime;
  /** いま映っている場面の放送時刻（録画で、放送時刻が分かるときだけ） */
  const wallClock =
    broadcastStart === undefined ? undefined : () => broadcastStart + position() * 1000;
  const [visible, setVisible] = useState(true);
  const [menuOpen, setMenuOpen] = useState(false);
  const controlsShown = visible || menuOpen;
  const [fullscreen, setFullscreen] = useState(false);
  // 押せないボタンを押したときの理由（タッチでは title が見えないので、しばらく映像の上に出す）
  const [notice, setNotice] = useState<string>();
  const noticeTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const flash = (message: string) => {
    setNotice(message);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(undefined), 3000);
  };
  useCmAutoSkip(
    video,
    autoSkipCmSetting.use() ? cm : undefined,
    () => {
      const to = cmSkipTarget(cm, cmPosition.current(), {
        minRemaining: CM_SKIP_MIN_REMAINING_SEC * cmSecond,
        reachableEnd: cmReachableEnd(),
      });
      return to === undefined ? undefined : { to, skip: () => skipCm(to) };
    },
    () => flash(t('player.cmAutoSkipped')),
  );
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
  const playingRecording = timeline.kind === 'live' && isPlayingRecording(timeline.recording);
  useEffect(() => {
    if (!playingRecording || !onRecordingEnd) return;
    video.addEventListener('ended', onRecordingEnd);
    return () => video.removeEventListener('ended', onRecordingEnd);
  }, [video, playingRecording, onRecordingEnd]);

  const togglePlay = () => {
    if (video.paused) void video.play().catch(() => {});
    else video.pause();
  };
  // 音量は操作したときだけ覚える（副音声の切り替えなどでプログラムから消した音は覚えない）
  const toggleMute = () => {
    sound.muted = !sound.muted;
    if (!sound.muted && scaled.userVolume === 0) scaled.setUserVolume(0.5);
    savePlayerVolume({ volume: scaled.userVolume, muted: sound.muted });
  };
  // いまのフレームを PNG で保存する。設定でオンにしていれば、クリップボードにもコピーする
  const takeScreenshot = () => {
    const copy = screenshotClipboardEnabled();
    const unavailable = copy ? clipboardImageUnavailable() : undefined;
    // 表示しているものだけを、設定で重ねるとしたものだけ重ねる
    const overlay = screenshotOverlaySetting.get();
    const image = captureFrame(video, {
      captions: overlay.captions && captions?.value === true,
      comments: overlay.comments && commentsOn,
      clock: overlay.clock && clockOn && wallClock ? wallClock() : undefined,
    });
    // クリップボードへの書き込みは押した操作の中で始める。保存はコピーを待たない
    const copying =
      copy && !unavailable
        ? copyImage(image).then(
            () => 'copied' as const,
            () => 'failed' as const,
          )
        : undefined;
    void image
      .then(
        async (blob): Promise<ScreenshotOutcome> => {
          downloadImage(blob, screenshotFileName(new Date()));
          if (unavailable) return { saved: true, copy: 'unavailable', reason: unavailable };
          return { saved: true, copy: copying ? await copying : 'off' };
        },
        (error: unknown): ScreenshotOutcome => ({ saved: false, error }),
      )
      .then((outcome) => flash(screenshotMessage(outcome)));
  };
  const goFullscreen = () => {
    if (fullscreenTarget.current) toggleFullscreen(fullscreenTarget.current);
  };
  // 実況コメントを流すか切り替える。流せないときは何もしない（ボタンでは押したときに理由を出す）
  const toggleComments = () => {
    if (comments && !comments.disabledReason) comments.onChange(!comments.value);
  };
  const commentsOn = comments?.value === true && !comments.disabledReason;
  // クリップを作り始める。作れないときは理由を出す
  const startClip = () => {
    if (!clip) return;
    const reason = clip.disabledReason ?? clip.onStart();
    if (reason) flash(reason);
  };
  const commentsActionLabel = comments?.value ? t('comments.hide') : t('comments.show');

  const seekBy = (seconds: number) => {
    if (timeline.kind === 'recorded') {
      seekRecorded(video, timeline, timeline.offset + video.currentTime + seconds);
      return;
    }
    if (timeline.kind === 'live') {
      const target = resolveLiveSeekBy({
        wall: liveWallTime(video, fragments, timeline),
        seconds,
        now: Date.now(),
        fragments,
        seekableEnd: seekableEnd(video),
        recording: timeline.recording,
      });
      if (target) {
        applyLiveSeek(video, timeline, target);
        return;
      }
    }
    // 放送時刻で動かないときは、つながった再生位置のまま動く
    const end = seekableEnd(video);
    video.currentTime = Math.max(seekableStart(video), Math.min(end, video.currentTime + seconds));
  };

  useMediaSession(video, {
    info,
    seekBy,
    seekTo:
      timeline.kind === 'recorded'
        ? (to) => seekRecorded(video, timeline, to)
        : timeline.kind === 'file'
          ? (to) => {
              video.currentTime = to;
            }
          : undefined,
    position:
      timeline.kind === 'recorded'
        ? () => ({ position: position(), duration: timeline.duration })
        : timeline.kind === 'file'
          ? () => ({ position: video.currentTime, duration: video.duration })
          : undefined,
  });
  useWakeLock(video);
  useWatchHistory(video, history);

  const togglePip = () => {
    if (!pip) return;
    if (pip.unavailable && !pip.active) return flash(pip.unavailable);
    void pip.toggle(video).then((error) => {
      if (error) flash(error);
    });
  };

  // キーボード操作（プレイヤーにフォーカスがあるとき）
  const onKeyDown = (e: React.KeyboardEvent) => {
    // 小窓（PiP）の中の要素は別の window のものなので、instanceof ではなく tagName で見る
    const target = e.target as Element;
    if (target.tagName === 'INPUT' || target.tagName === 'SELECT') return;
    // 設定のスライダーは矢印キーで動かすので、シークにしない
    if (target.closest?.('[role="slider"]')) return;
    // データ放送が出ているあいだは、矢印・Enter・数字などをデータ放送の操作に使う。
    // 映像の部分もボタンだが、そこにフォーカスがあるときの Enter はデータ放送に渡す
    const onButton = target.tagName === 'BUTTON' && target !== tapAreaRef.current;
    if (dataBroadcastKey?.(e.key, onButton)) {
      e.preventDefault();
      return;
    }
    // 字幕がない・実況コメントを出せないときは、そのキーを奪わずにほかへ渡す
    const keys: [string, (() => void) | undefined][] = [
      [' ', togglePlay],
      ['k', togglePlay],
      ['m', toggleMute],
      ['f', goFullscreen],
      ['i', pip ? togglePip : undefined],
      ['s', takeScreenshot],
      ['x', clip ? startClip : undefined],
      ['c', captions && (() => captions.onChange(!captions.value))],
      ['d', comments && !comments.disabledReason ? toggleComments : undefined],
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
      // 時計とメニューの大きさをプレイヤーの大きさから決める（コンテナクエリ）
      className={cn(
        'absolute inset-0 flex flex-col justify-end outline-none select-none [container-type:size]',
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
        aria-label={playback.paused ? t('player.play') : t('player.pause')}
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

      {wallClock && clockOn && <BroadcastClock video={video} wallTime={wallClock} />}

      {/* タッチの画面では、操作部を出したときに中央へ大きな再生・一時停止ボタンと、10 秒戻る・進むボタンを出す */}
      <TouchControls
        video={video}
        hls={hls}
        timeline={timeline}
        fragments={fragments}
        paused={playback.paused}
        shown={visible || menuOpen}
        onPlay={() => {
          togglePlay();
          show();
        }}
        onSeek={(seconds) => {
          seekBy(seconds);
          show();
        }}
        onBlocked={(message) => {
          flash(message);
          show();
        }}
      />

      <div
        ref={controlsRef}
        className={cn(
          'relative bg-linear-to-t from-black/80 via-black/40 to-transparent px-3 pt-8 pb-2 text-white transition-opacity duration-200',
          visible || menuOpen ? 'opacity-100' : 'pointer-events-none opacity-0',
        )}
      >
        <SeekBar
          video={video}
          hls={hls}
          timeline={timeline}
          heatmap={heatmap}
          cm={cm}
          onActivity={show}
        />
        <div className="mt-1 flex items-center gap-1">
          <IconButton
            label={playback.paused ? t('player.play') : t('player.pause')}
            onClick={togglePlay}
          >
            {playback.paused ? <Play className="size-5" /> : <Pause className="size-5" />}
          </IconButton>
          <Volume sound={sound} scaled={scaled} muted={playback.muted} onMute={toggleMute} />
          <TimeLabel video={video} hls={hls} timeline={timeline} />
          <span className="flex-1" />
          {clip && (
            <IconButton
              label={clip.disabledReason ?? t('clip.start')}
              disabled={clip.disabledReason !== undefined}
              onClick={startClip}
            >
              <Scissors className="size-5" />
            </IconButton>
          )}
          <IconButton label={t('player.screenshot')} onClick={takeScreenshot}>
            <Camera className="size-5" />
          </IconButton>
          {captions && (
            <IconButton
              label={captions.value ? t('player.captions.hide') : t('player.captions.show')}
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
              label={comments.disabledReason ?? commentsActionLabel}
              title={
                comments.disabledReason ??
                [commentsActionLabel, comments.label].filter(Boolean).join('\n')
              }
              pressed={comments.disabledReason ? undefined : comments.value}
              disabled={comments.disabledReason !== undefined}
              onClick={() => {
                if (comments.disabledReason) flash(comments.disabledReason);
                else toggleComments();
              }}
            >
              {commentsOn ? (
                <MessageSquareText className="size-5" />
              ) : (
                <MessageSquareOff className="size-5" />
              )}
            </IconButton>
          )}
          {(audio || quality || speed || wallClock || timeline.kind === 'live') && (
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
                  speed={speed}
                  clock={wallClock ? { value: clockOn, onChange: clockSetting.set } : undefined}
                  beforeProgram={
                    timeline.kind === 'live'
                      ? { value: beforeProgramOn, onChange: beforeProgramSetting.set }
                      : undefined
                  }
                  unrecorded={
                    timeline.kind !== 'live' && timeline.program
                      ? { value: unrecordedOn, onChange: unrecordedSetting.set }
                      : undefined
                  }
                  onClose={() => setMenuOpen(false)}
                />
              )}
            </div>
          )}
          {pip && (
            <IconButton
              label={pip.active ? t('player.pip.exit') : (pip.unavailable ?? t('player.pip'))}
              pressed={pip.active}
              disabled={!pip.active && pip.unavailable !== undefined}
              onClick={togglePip}
            >
              <PictureInPicture2 className="size-5" />
            </IconButton>
          )}
          {/* 小窓の中では全画面にできない */}
          {!pip?.active && (
            <IconButton
              label={fullscreen ? t('player.fullscreen.exit') : t('player.fullscreen')}
              onClick={goFullscreen}
            >
              {fullscreen ? <Minimize className="size-5" /> : <Maximize className="size-5" />}
            </IconButton>
          )}
        </div>
      </div>

      {/* 操作部より後に置いて、操作部の透明な上の端に重なっても押せるようにする */}
      <div
        className="pointer-events-none absolute inset-x-3 flex flex-col items-end gap-2 text-white transition-[bottom] duration-200"
        // 操作部の上の端は透明なグラデーション（pt-8 = 2rem）なので、その分は下げる
        style={{ bottom: controlsShown ? `calc(${controlsHeight}px - 1.5rem)` : '1rem' }}
      >
        {notice && (
          <p className="max-w-[min(24rem,100%)] rounded bg-black/80 px-2 py-1 text-sm">{notice}</p>
        )}
        {cm && cm.length > 0 && !menuOpen && (
          <CmSkipButton
            video={video}
            cm={cm}
            position={cmPosition}
            second={cmSecond}
            reachableEnd={cmReachableEnd}
            // タッチの画面では、操作部を出すと中央の「10 秒進む」と重なるので、隠れているときだけ出す
            hiddenOnTouch={controlsShown}
            onSkip={(to) => {
              skipCm(to);
              show();
            }}
          />
        )}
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

/** CM の終わりまでこれより短ければ、スキップのボタンを出さない（秒） */
const CM_SKIP_MIN_REMAINING_SEC = 2;

/**
 * 今いる CM の区間の終わりが分かっていて、そこへ飛べるとき、映像の右下に出す「CM をスキップ」のボタン。
 * 再生位置に合わせて出し入れするので、操作部ごと描き直さないよう、ここで再生位置を見直す
 */
const CmSkipButton = ({
  video,
  cm,
  position,
  second,
  reachableEnd,
  hiddenOnTouch,
  onSkip,
}: {
  video: HTMLVideoElement;
  cm: readonly Span[];
  /** 再生している位置（cm と同じ単位） */
  position: RefObject<() => number | undefined>;
  /** cm の単位で 1 秒 */
  second: number;
  /** 再生できるいちばん先（cm と同じ単位） */
  reachableEnd: () => number;
  hiddenOnTouch: boolean;
  onSkip: (to: number) => void;
}) => {
  useTick(video, 500);
  const target = cmSkipTarget(cm, position.current(), {
    minRemaining: CM_SKIP_MIN_REMAINING_SEC * second,
    reachableEnd: reachableEnd(),
  });
  if (target === undefined) return null;
  return (
    <button
      type="button"
      className={cn(
        'pointer-events-auto flex items-center gap-1.5 rounded border border-white/30 bg-black/70 py-2 pr-3 pl-4 text-sm text-white hover:bg-black/85',
        hiddenOnTouch && 'pointer-coarse:hidden',
      )}
      onClick={() => onSkip(target)}
    >
      {t('player.skipCm')}
      <SkipForward className="size-4 fill-current" />
    </button>
  );
};

/** CM の自動スキップで、CM に入ったかをどれだけの間隔で見直すか */
const CM_AUTO_SKIP_INTERVAL_MS = 250;

/**
 * CM の自動スキップ。再生中に「CM をスキップ」を出せる位置（cmSkipTarget）に来たら、すぐに CM の終わりへ飛ぶ。
 * 同じ CM は 1 回だけ飛ばす（飛ばしたあとに自分で戻ったら見せる）。止めているときは飛ばない。
 * cm がなければ（設定がオフ・CM の流れないチャンネル）何もしない
 */
const useCmAutoSkip = (
  video: HTMLVideoElement,
  cm: readonly Span[] | undefined,
  target: () => { to: number; skip: () => void } | undefined,
  onSkipped: () => void,
) => {
  const latest = useRef({ target, onSkipped });
  latest.current = { target, onSkipped };
  // 飛ばした CM は、画質を変えたり CM の区間を読み直したりしても覚えておく
  const next = useMemo(createCmAutoSkip, []);
  const enabled = !!cm?.length;
  useEffect(() => {
    if (!enabled) return;
    const check = () => {
      if (video.paused || video.seeking) return;
      const found = latest.current.target();
      if (found && next(found.to) !== undefined) {
        found.skip();
        latest.current.onSkipped();
      }
    };
    check();
    const id = setInterval(check, CM_AUTO_SKIP_INTERVAL_MS);
    video.addEventListener('playing', check);
    return () => {
      clearInterval(id);
      video.removeEventListener('playing', check);
    };
  }, [video, enabled, next]);
};

/** CM の区間の音量と明るさを、どれだけの間隔で見直すか（CM に入ってすぐ下げる） */
const CM_EFFECT_INTERVAL_MS = 250;

/**
 * CM の区間を再生している間、音量と映像の明るさを設定の割合にする。CM を出ると戻す。
 * cm がない（CM の流れないチャンネル）か、どちらも 100 % なら何もしない
 */
const useCmEffect = (
  video: HTMLVideoElement,
  scaled: ScaledVolume,
  cm: readonly Span[] | undefined,
  effect: CmEffect,
  position: RefObject<() => number | undefined>,
) => {
  useEffect(() => {
    if (!cm?.length || (effect.volume === 100 && effect.brightness === 100)) return;
    const update = () => {
      const factors = cmFactors(effect, isInCm(cm, position.current()));
      scaled.setFactor(factors.volume);
      video.style.filter = factors.brightness < 1 ? `brightness(${factors.brightness})` : '';
    };
    update();
    const id = setInterval(update, CM_EFFECT_INTERVAL_MS);
    video.addEventListener('seeked', update);
    return () => {
      clearInterval(id);
      video.removeEventListener('seeked', update);
      scaled.setFactor(1);
      video.style.filter = '';
    };
  }, [video, scaled, cm, effect, position]);
};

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

const Volume = ({
  sound,
  scaled,
  muted,
  onMute,
}: {
  sound: HTMLMediaElement;
  /** 音量。CM の間は下げているので、スライダーにはユーザーが選んだ音量を出す（音量が変われば操作部ごと描き直す） */
  scaled: ScaledVolume;
  muted: boolean;
  onMute: () => void;
}) => {
  const level = muted ? 0 : scaled.userVolume;
  return (
    <div className="group/volume flex items-center">
      <IconButton label={muted ? t('player.unmute') : t('player.mute')} onClick={onMute}>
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
        aria-label={t('player.volume')}
        className="w-0 accent-white opacity-0 transition-all group-hover/volume:w-20 group-hover/volume:opacity-100 focus-visible:w-20 focus-visible:opacity-100"
        onChange={(e) => {
          const next = Number(e.target.value);
          scaled.setUserVolume(next);
          sound.muted = next === 0;
          savePlayerVolume({ volume: next, muted: sound.muted });
        }}
      />
    </div>
  );
};

/** ライブの最新の位置を再生していて、これ以上進めないか（録画から再生しているときは進める） */
const atLiveEdge = (
  video: HTMLVideoElement,
  hls: Media['hls'],
  fragments: ReturnType<typeof useFragments>,
  timeline: Timeline,
) => {
  if (timeline.kind !== 'live' || isPlayingRecording(timeline.recording)) return false;
  return isAtLiveEdge({
    wall: liveWallTime(video, fragments, timeline),
    now: Date.now(),
    currentTime: video.currentTime,
    edge: hls?.liveSyncPosition ?? seekableEnd(video),
  });
};

/** タッチの画面の中央の操作。YouTube のように再生・一時停止の左右に 10 秒戻る・進むを置く */
const TouchControls = ({
  video,
  hls,
  timeline,
  fragments,
  paused,
  shown,
  onPlay,
  onSeek,
  onBlocked,
}: {
  video: HTMLVideoElement;
  hls: Media['hls'];
  timeline: Timeline;
  fragments: ReturnType<typeof useFragments>;
  paused: boolean;
  shown: boolean;
  onPlay: () => void;
  onSeek: (seconds: number) => void;
  onBlocked: (message: string) => void;
}) => {
  // ライブの最新の位置に追いついたかを見直す
  useTick(video, 1000);
  const forwardBlocked = atLiveEdge(video, hls, fragments, timeline);
  return (
    <div
      className={cn(
        'absolute top-1/2 left-1/2 hidden -translate-1/2 items-center gap-[clamp(1.5rem,10cqw,4rem)] transition-opacity duration-200 pointer-coarse:flex',
        shown ? 'opacity-100' : 'pointer-events-none opacity-0',
      )}
    >
      <SkipButton direction="back" label={t('player.rewind')} onClick={() => onSeek(-10)} />
      <button
        type="button"
        aria-label={paused ? t('player.play') : t('player.pause')}
        className="flex size-16 items-center justify-center rounded-full border-0 bg-black/50 p-0 text-white"
        onClick={onPlay}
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
        disabled={forwardBlocked}
        onClick={() => (forwardBlocked ? onBlocked(t('player.forward.atLive')) : onSeek(10))}
      />
    </div>
  );
};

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
