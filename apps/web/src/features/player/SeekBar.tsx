import { cn } from 'cn';
import {
  type PointerEvent as ReactPointerEvent,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { t } from '../../i18n/index.ts';
import type { Span } from '../../lib/cmDetect.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import type { Media } from './HlsVideo.tsx';
import type { ProgramSpan, Timeline } from './PlayerControls.tsx';
import { beforeProgramSetting, unrecordedSetting } from './playerPrefs.ts';
import { livePreviewUrl, type PreviewImage, recordedPreview } from './preview.ts';
import { liveWallTime, seekLive, seekRecorded } from './seek.ts';
import { useStoryboard } from './storyboard.ts';
import {
  availableRanges,
  formatClock,
  formatProgramTime,
  isPlayingRecording,
  liveAvailableRanges,
  liveBarRange,
  liveTimeLabel,
  programBoundaries,
  type Range,
  recordedBarSpan,
  recordedRanges,
  skipGap,
} from './timeline.ts';
import { useFragments } from './useFragments.ts';
import { useTick } from './useTick.ts';

/** 再生バーに出すもの。位置はどれもバーの中の 0〜1 */
export type Bar = {
  /** 再生位置（0〜1）。ここまでを再生済みの色にする */
  position: number;
  /** 再生できる範囲（白） */
  ranges: { from: number; to: number }[];
  /** ここより右は未来（ライブ）で、ここまでしか動かせない（0〜1） */
  maxSeekable: number;
  /** 番組の切れ目（0〜1） */
  marks?: number[];
  /** CM の区間（0〜1） */
  cm?: { from: number; to: number }[];
  /** 0〜1 の位置へ動く */
  seek: (ratio: number) => void;
  /** 0〜1 の位置の時刻の表示 */
  label: (ratio: number) => string;
  /** 0〜1 の位置の画像。画像がない位置（未来や見ていない区間）なら undefined */
  preview?: (ratio: number) => PreviewImage | undefined;
};

const clamp01 = (n: number) => Math.max(0, Math.min(1, n));

/** CM の区間を 0〜1 にする（バーの外は切り詰め、外に出たものは捨てる） */
const cmRatios = (cm: readonly Span[] | undefined, ratio: (at: number) => number) =>
  cm?.map((r) => ({ from: ratio(r.from), to: ratio(r.to) })).filter((r) => r.to > r.from);

const useBar = (
  video: HTMLVideoElement,
  hls: Media['hls'],
  timeline: Timeline,
  cm: readonly Span[] | undefined,
): Bar | undefined => {
  useTick(video);
  const fragments = useFragments(hls);
  const beforeProgram = beforeProgramSetting.use();
  const unrecorded = unrecordedSetting.use();
  // 録画は全体のスプライト画像を使う（ライブの録画中のファイルは伸びていくので作らない）
  const storyboard = useStoryboard(timeline.kind === 'live' ? undefined : timeline.videoFileId);

  if (timeline.kind === 'live') {
    if (!hls) return undefined;
    const { programStart, programEnd, recording } = timeline;
    const programs = timeline.programs ?? [];
    const now = liveWallTime(video, fragments, timeline);
    // 録画から再生しているときは、受信した区間ではなく録画の全体から選ぶ
    const received: Range[] = isPlayingRecording(recording) ? [] : availableRanges(fragments);
    const available = liveAvailableRanges(fragments, recording, Date.now());
    const range = liveBarRange({
      programStart,
      programEnd,
      earliest: available.length > 0 ? Math.min(...available.map((r) => r.from)) : undefined,
      now: Date.now(),
      beforeProgram,
    });
    const start = range.from;
    const span = range.to - range.from;
    const ratio = (wall: number) => clamp01((wall - start) / span);
    const ranges = available.map((r) => ({ from: ratio(r.from), to: ratio(r.to) }));
    const position = now !== undefined ? ratio(now) : 1;
    return {
      position,
      ranges,
      maxSeekable: ratio(Date.now()),
      // ライブの CM の区間は CM の長さの分まで来る（まだ流れていない先も）ので、いままでで切る
      cm: cmRatios(cm, (wall) => ratio(Math.min(wall, Date.now()))),
      // 伸ばした部分の番組の切れ目と、放送中の番組の開始
      marks: programBoundaries(programs, start, range.to)
        .filter((at) => programStart === undefined || at <= programStart)
        .map(ratio),
      seek: (r) => seekLive(video, fragments, timeline, start + r * span),
      // 放送中の番組の開始からの時間。それより前はマイナスの時間と、そのときの番組名
      label: (r) => {
        const wall = start + r * span;
        return liveTimeLabel({ wall, programStart, programs }) ?? formatClock(wall);
      },
      preview: (r) => {
        const wall = start + r * span;
        if (wall > Date.now()) return undefined;
        const live = timeline.preview && livePreviewUrl(timeline.preview, received, wall);
        if (live) return { kind: 'image', url: live };
        // 見ていない区間は録画中のファイルから
        if (recording?.videoFileId === undefined || wall < recording.from) return undefined;
        const recorded = (Date.now() - recording.from) / 1000;
        return recordedPreview(recording.videoFileId, (wall - recording.from) / 1000, recorded);
      },
    };
  }

  if (timeline.kind === 'recorded') {
    const { duration, offset } = timeline;
    if (!duration) return undefined;
    // 録画はどこへでも動ける（変換済みでないところは変換し直す）ので、録画の全体を再生できる範囲にする
    return fileBar({
      duration,
      current: offset + video.currentTime,
      program: timeline.program,
      unrecorded,
      cm,
      storyboard,
      videoFileId: timeline.videoFileId,
      seekTo: (sec) => seekRecorded(video, timeline, sec),
    });
  }

  // ファイルは Range で読めるのでどこへでも動ける。読み込み済みの範囲だけにすると、
  // シークした先より左が再生済みの色にならない
  const duration = video.duration;
  if (!Number.isFinite(duration) || duration <= 0) return undefined;
  return fileBar({
    duration,
    current: video.currentTime,
    program: timeline.program,
    unrecorded,
    cm,
    storyboard,
    videoFileId: timeline.videoFileId,
    gaps: timeline.gaps,
    seekTo: (sec) => {
      video.currentTime = sec;
    },
  });
};

/** 録画の終わりより右の録っていない部分を押したときに、終わりからどれだけ手前へ動くか（秒） */
const UNRECORDED_END_MARGIN_SEC = 3;

/**
 * 録画の再生バー。位置はファイルの先頭からの秒（current）。番組の途中から録った・途中で止まった録画は、
 * unrecorded（設定）なら番組の全体までバーを伸ばし、録っていない部分は再生できない色にする。そこを押すと録画の端へ動く
 */
const fileBar = ({
  duration,
  current,
  program,
  unrecorded,
  cm,
  storyboard,
  videoFileId,
  gaps,
  seekTo,
}: {
  duration: number;
  current: number;
  program: ProgramSpan | undefined;
  unrecorded: boolean;
  cm: readonly Span[] | undefined;
  storyboard: ReturnType<typeof useStoryboard>;
  videoFileId: number | undefined;
  /** 受信の途切れを黒で埋めた区間（秒）。再生できない色にし、押したら次の録れている部分へ動く */
  gaps?: readonly Range[];
  seekTo: (sec: number) => void;
}): Bar => {
  const span = recordedBarSpan(duration, program, unrecorded);
  const length = span.to - span.from;
  const ratio = (sec: number) => clamp01((sec - span.from) / length);
  const secAt = (r: number) => span.from + r * length;
  return {
    position: ratio(current),
    ranges: recordedRanges(duration, gaps).map((r) => ({ from: ratio(r.from), to: ratio(r.to) })),
    maxSeekable: 1,
    cm: cmRatios(cm, ratio),
    // 録っていない部分を押したら録画の端へ（黒で埋めた区間なら次の録れている部分へ）。右の端（途中で止まった・録画中）は、終わってしまわないよう少し手前にする
    seek: (r) => {
      const sec = secAt(r);
      seekTo(
        sec > duration
          ? Math.max(0, duration - UNRECORDED_END_MARGIN_SEC)
          : Math.max(0, skipGap(sec, gaps)),
      );
    },
    label: (r) => formatProgramTime(secAt(r) - (program?.start ?? 0)),
    preview: (r) => {
      const sec = secAt(r);
      if (videoFileId === undefined || sec < 0 || sec > duration || skipGap(sec, gaps) !== sec)
        return undefined;
      return recordedPreview(videoFileId, sec, duration, storyboard);
    },
  };
};

export const SeekBar = ({
  video,
  hls,
  timeline,
  heatmap,
  cm,
  onActivity,
}: {
  video: HTMLVideoElement;
  hls: Media['hls'];
  timeline: Timeline;
  heatmap?: readonly number[];
  /** CM の区間。単位は録画ならファイルの先頭からの秒数、ライブなら放送時刻（Unix ミリ秒） */
  cm?: readonly Span[];
  onActivity: () => void;
}) => {
  const bar = useBar(video, hls, timeline, cm);
  return <SeekBarView bar={bar} heatmap={heatmap} onActivity={onActivity} />;
};

/**
 * 再生バーの見た目と操作。何を再生しているかは知らず、bar の位置を出して bar.seek を呼ぶだけ
 * （手元のプレイヤーと TV のリモコンで同じものを使う）
 */
export const SeekBarView = ({
  bar,
  heatmap,
  disabled = false,
  onActivity,
}: {
  bar: Bar | undefined;
  heatmap?: readonly number[];
  disabled?: boolean;
  onActivity?: () => void;
}) => {
  const ref = useRef<HTMLDivElement>(null);
  const [hover, setHover] = useState<number>();
  const [drag, setDrag] = useState<number>();
  // pointerup はドラッグの開始と同じ描画の間に来ることがあるので、state ではなく ref で見る
  const dragging = useRef(false);

  if (!bar) return <div className="h-4" />;

  const ratioOf = (e: ReactPointerEvent) => {
    const rect = ref.current?.getBoundingClientRect();
    if (!rect) return 0;
    return Math.min(bar.maxSeekable, clamp01((e.clientX - rect.left) / rect.width));
  };
  const position = drag ?? bar.position;
  const shown = drag ?? hover;

  return (
    <div
      ref={ref}
      role="slider"
      tabIndex={-1}
      aria-label={t('player.seekBar')}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(position * 100)}
      aria-valuetext={bar.label(position)}
      aria-disabled={disabled}
      className={cn(
        'group relative flex h-4 touch-none items-center',
        disabled ? 'pointer-events-none opacity-50' : 'cursor-pointer',
      )}
      onPointerDown={(e) => {
        try {
          e.currentTarget.setPointerCapture(e.pointerId);
        } catch {
          // 取れなくてもバーの上なら動かせる
        }
        dragging.current = true;
        setDrag(ratioOf(e));
        onActivity?.();
      }}
      onPointerMove={(e) => {
        const r = ratioOf(e);
        setHover(r);
        if (dragging.current) setDrag(r);
        onActivity?.();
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
          style={{ left: `${bar.maxSeekable * 100}%` }}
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
          const to = Math.min(r.to, bar.position);
          if (to <= r.from) return null;
          return (
            <div
              key={`played:${r.from}`}
              className="absolute inset-y-0 bg-primary"
              style={{ left: `${r.from * 100}%`, width: `${(to - r.from) * 100}%` }}
            />
          );
        })}
        {/* CM の区間。再生済みの上にも見えるよう、後に重ねる */}
        {bar.cm?.map((r) => (
          <div
            key={`cm:${r.from}`}
            title={t('player.seekBar.cm')}
            className="absolute inset-y-0 bg-yellow-400/90"
            style={{ left: `${r.from * 100}%`, width: `${(r.to - r.from) * 100}%` }}
          />
        ))}
      </div>
      <div
        className="absolute size-3 -translate-x-1/2 rounded-full bg-primary transition-transform group-hover:scale-125"
        style={{ left: `${position * 100}%` }}
      />
      {shown !== undefined && (
        <SeekTooltip ratio={shown} label={bar.label(shown)} preview={bar.preview?.(shown)} />
      )}
    </div>
  );
};

/** 縮小画像の大きさ（px）。transcoder は 16:9 で作る */
const PREVIEW_WIDTH = 176;
const PREVIEW_HEIGHT = (PREVIEW_WIDTH * 9) / 16;
/** カーソルを止めてから画像を読むまで（ms）。動かしている間は読まない */
const PREVIEW_DELAY = 120;

/**
 * カーソルの位置の時刻と、その位置の画像。画像も時刻だけのときも、バーの端で切れないよう、バーの内側に収める。
 * スプライト画像は読み込み済みなので待たずに切り出す。1 枚ずつの画像はカーソルが止まってから読み、
 * 読めない画像（見ていない区間や消えたセグメント）は出さず、時刻だけにする
 */
const SeekTooltip = ({
  ratio,
  label,
  preview,
}: {
  ratio: number;
  label: string;
  preview: PreviewImage | undefined;
}) => {
  const sprite = preview?.kind === 'sprite' ? preview : undefined;
  const single = preview?.kind === 'image' ? preview.url : undefined;
  const url = useDebounced(single, PREVIEW_DELAY);
  const [loaded, setLoaded] = useState<string>();
  const [failed, setFailed] = useState<string>();
  // 位置が画像のない区間に入ったら、前の画像を出し続けない
  useEffect(() => {
    if (single === undefined) setLoaded(undefined);
  }, [single]);
  const showImage = sprite !== undefined || (single !== undefined && loaded !== undefined);
  // 時刻だけのときは幅が決まっていないので、描く前に測って端で止める位置を決める
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    if (ref.current) setWidth(ref.current.offsetWidth);
  });
  const half = (showImage ? Math.max(PREVIEW_WIDTH, width) : width) / 2;
  return (
    <div
      ref={ref}
      className="pointer-events-none absolute bottom-5 flex -translate-x-1/2 flex-col items-center gap-1"
      style={{ left: `clamp(${half}px, ${ratio * 100}%, calc(100% - ${half}px))` }}
    >
      {sprite && (
        <div
          className="rounded border border-white/30 bg-black shadow-lg"
          style={{
            width: PREVIEW_WIDTH,
            height: PREVIEW_HEIGHT,
            backgroundImage: `url(${sprite.url})`,
            // 枠の下まで含めた大きさで 1 マスを合わせる
            backgroundOrigin: 'border-box',
            backgroundSize: `${sprite.columns * PREVIEW_WIDTH}px ${sprite.sheetRows * PREVIEW_HEIGHT}px`,
            backgroundPosition: `-${sprite.column * PREVIEW_WIDTH}px -${sprite.row * PREVIEW_HEIGHT}px`,
          }}
        />
      )}
      {single !== undefined && url !== undefined && url !== failed && (
        <img
          src={url}
          alt=""
          width={PREVIEW_WIDTH}
          height={PREVIEW_HEIGHT}
          className={
            showImage
              ? 'aspect-video rounded border border-white/30 bg-black object-cover shadow-lg'
              : 'hidden'
          }
          style={{ width: PREVIEW_WIDTH }}
          onLoad={() => setLoaded(url)}
          onError={() => {
            setFailed(url);
            setLoaded(undefined);
          }}
        />
      )}
      <div className="rounded bg-black/80 px-1.5 py-0.5 text-xs whitespace-nowrap">{label}</div>
    </div>
  );
};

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
