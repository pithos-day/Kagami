import { cn } from 'cn';
import { ChevronLeft, ChevronRight, Pause, Play } from 'lucide-react';
import {
  type FormEvent,
  type ReactNode,
  type PointerEvent as ReactPointerEvent,
  useEffect,
  useRef,
  useState,
} from 'react';
import type { Clip, LiveClipRequest, RecordedClipRequest } from '../../api/kagami/clips.ts';
import { useCreateClip } from '../../api/kagami/clips.ts';
import { t } from '../../i18n/index.ts';
import {
  beforeAnchor,
  CLIP_TITLE_MAX,
  type ClipProblem,
  clipProblem,
  clipSeconds,
  initialSelection,
  moveEdge,
  moveSelection,
  type Span,
} from '../../lib/clipRange.ts';

/**
 * エディタに渡す、クリップの元（ライブで見た区間か録画）。時間はどれもミリ秒で、ライブは放送時刻、録画はファイルの先頭から。
 * プレビューの video の再生位置（秒）との変換も元ごとに違う
 */
export type ClipEditorSource = {
  /** ボタンを押した位置と、そこから前 3 分 */
  anchor: number;
  window: Span;
  /** 映像が残っている区間。分からないうちは undefined（ライブで読み込み中）。録画は窓の全体 */
  available: Span[] | undefined;
  /** 読み込めなかったときの理由 */
  error?: string;
  /** プレビューの video を描く。用意ができたら onVideo に渡す */
  preview: (onVideo: (video: HTMLVideoElement | null) => void) => ReactNode;
  /** 時間 → video の再生位置（秒）。まだ分からなければ undefined */
  toMediaTime: (ms: number) => number | undefined;
  /** video の再生位置（秒） → 時間 */
  fromMediaTime: (seconds: number) => number | undefined;
  /** 時間の縮小画像（タイムラインに並べる）。映像がなければ undefined */
  thumbnailUrl: (ms: number) => string | undefined;
  /** タイトルの初期値（番組名） */
  defaultTitle: string;
  /** server に送る依頼 */
  request: (selection: Span, title: string) => LiveClipRequest | RecordedClipRequest;
};

/** タイムラインに並べる縮小画像の数 */
const THUMBNAILS = 10;
/** 終了の端を動かしたとき、プレビューは終わりのこの長さ前から再生する */
const END_PREVIEW_MS = 3000;

const PROBLEM_MESSAGE: Record<ClipProblem, Parameters<typeof t>[0]> = {
  short: 'clip.problem.short',
  long: 'clip.problem.long',
  outside: 'clip.problem.outside',
  unavailable: 'clip.problem.unavailable',
  title: 'clip.problem.title',
};

/**
 * クリップのエディタ。プレイヤーの上に重ねるダイアログで、押した位置から前 3 分の中で 5〜60 秒を選び、タイトルを付けて作る。
 * 選んだ範囲だけを繰り返し再生する。作れない範囲やタイトルのときは、理由を出して作成のボタンを押せなくする
 */
export const ClipEditor = ({
  source,
  onClose,
  onCreated,
}: {
  source: ClipEditorSource;
  onClose: () => void;
  onCreated: (clip: Clip) => void;
}) => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const create = useCreateClip();
  const [title, setTitle] = useState(source.defaultTitle);
  const [selection, setSelection] = useState<Span>();
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const { window, available } = source;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (dialog && !dialog.open) dialog.showModal();
  }, []);

  // 映像の残っている区間が分かったら、押した位置の直前を選んでおく
  const ready = available !== undefined;
  if (ready && selection === undefined) setSelection(initialSelection(window, available));

  const problem = selection ? clipProblem({ selection, window, title, available }) : undefined;
  const footage =
    available === undefined || available.some((r) => r.to > window.from && r.from < window.to);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!selection || problem || create.isPending) return;
    create.mutate(source.request(selection, title.trim()), { onSuccess: onCreated });
  };

  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: キーボードでは Esc で閉じられる（dialog の既定の動き）
    <dialog
      ref={dialogRef}
      className="program-dialog clip-editor"
      aria-labelledby="clip-editor-title"
      onClose={onClose}
      onClick={(e) => {
        // 背景（dialog の外側）を押したら閉じる
        const r = e.currentTarget.getBoundingClientRect();
        const inside =
          e.clientX >= r.left &&
          e.clientX <= r.right &&
          e.clientY >= r.top &&
          e.clientY <= r.bottom;
        if (e.target === e.currentTarget && !inside) onClose();
      }}
    >
      <form onSubmit={submit} className="flex min-h-0 flex-col gap-3">
        <h2 id="clip-editor-title">{t('clip.editor.title')}</h2>
        <div className="program-dialog-body flex flex-col gap-3">
          <p className="program-dialog-meta">{t('clip.editor.help')}</p>
          <div className="player">
            {source.preview(setVideo)}
            {!ready && !source.error && (
              <p className="absolute inset-0 m-0 flex items-center justify-center text-white">
                {t('clip.editor.loading')}
              </p>
            )}
          </div>
          {source.error && (
            <p className="error">{t('clip.editor.loadError', { error: source.error })}</p>
          )}
          {ready && !footage && <p className="error">{t('clip.editor.noFootage')}</p>}
          {selection && (
            <SelectionEditor
              source={source}
              selection={selection}
              onChange={setSelection}
              video={video}
            />
          )}
          <label className="flex flex-col gap-1">
            <span className="text-sm font-medium">{t('clip.editor.titleLabel')}</span>
            <input
              type="text"
              value={title}
              maxLength={CLIP_TITLE_MAX}
              onChange={(e) => setTitle(e.target.value)}
              // 範囲を選ぶキー（I・O）や再生のキーを取らない
              onKeyDown={(e) => e.stopPropagation()}
            />
          </label>
          {problem && ready && <p className="error">{t(PROBLEM_MESSAGE[problem])}</p>}
          {create.error && <p className="error">{create.error.message}</p>}
        </div>
        <footer className="program-dialog-actions">
          <button type="button" onClick={onClose}>
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            className="primary"
            disabled={!selection || problem !== undefined || create.isPending}
            title={problem ? t(PROBLEM_MESSAGE[problem]) : undefined}
          >
            {t('clip.editor.create')}
          </button>
        </footer>
      </form>
    </dialog>
  );
};

/**
 * 選んだ範囲の編集。プレビューの再生（範囲を繰り返す）、タイムライン（縮小画像・残っていない区間・選んだ範囲と両端のつまみ）、
 * 開始と終了の微調整、再生位置を端にするボタン
 */
const SelectionEditor = ({
  source,
  selection,
  onChange,
  video,
}: {
  source: ClipEditorSource;
  selection: Span;
  onChange: (selection: Span) => void;
  video: HTMLVideoElement | null;
}) => {
  const { window, anchor } = source;
  const span = window.to - window.from;
  const [playhead, setPlayhead] = useState<number>();
  const [paused, setPaused] = useState(false);
  const selectionRef = useRef(selection);
  selectionRef.current = selection;
  const sourceRef = useRef(source);
  sourceRef.current = source;

  /** プレビューを時間 ms へ動かす */
  const seek = (ms: number) => {
    const time = source.toMediaTime(ms);
    if (video && time !== undefined && Number.isFinite(time)) video.currentTime = Math.max(0, time);
  };

  // 選んだ範囲だけを繰り返し再生する。範囲の外に出たら始まりへ戻す
  useEffect(() => {
    if (!video) return;
    const onTime = () => {
      const now = sourceRef.current.fromMediaTime(video.currentTime);
      setPlayhead(now);
      const s = selectionRef.current;
      if (now === undefined) return;
      if (now >= s.to || now < s.from - 1000) {
        const time = sourceRef.current.toMediaTime(s.from);
        if (time !== undefined) video.currentTime = Math.max(0, time);
      }
    };
    const onPlayState = () => setPaused(video.paused);
    // 読み込めたら選んだ範囲の始まりから再生する
    const onLoaded = () => {
      const time = sourceRef.current.toMediaTime(selectionRef.current.from);
      if (time !== undefined) video.currentTime = Math.max(0, time);
      void video.play().catch(() => {});
    };
    video.addEventListener('timeupdate', onTime);
    video.addEventListener('play', onPlayState);
    video.addEventListener('pause', onPlayState);
    video.addEventListener('loadedmetadata', onLoaded);
    if (video.readyState >= 1) onLoaded();
    return () => {
      video.removeEventListener('timeupdate', onTime);
      video.removeEventListener('play', onPlayState);
      video.removeEventListener('pause', onPlayState);
      video.removeEventListener('loadedmetadata', onLoaded);
    };
  }, [video]);

  /** 範囲を変えて、変えた端の近くからプレビューする */
  const change = (next: Span, edge: 'from' | 'to' | 'both') => {
    onChange(next);
    seek(edge === 'to' ? Math.max(next.from, next.to - END_PREVIEW_MS) : next.from);
  };
  const setEdge = (edge: 'from' | 'to', value: number) =>
    change(moveEdge(selection, edge, value, window), edge);
  const current = () => (video ? source.fromMediaTime(video.currentTime) : undefined);

  // I・O キーで、いまの再生位置を開始・終了にする。スペースで再生・一時停止
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement;
      if (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA') return;
      // ボタンにフォーカスがあるときのスペースは、そのボタンを押すのに使う
      if (e.key === ' ' && target.tagName === 'BUTTON') return;
      const now = video ? sourceRef.current.fromMediaTime(video.currentTime) : undefined;
      const s = selectionRef.current;
      if (e.key === 'i' && now !== undefined) {
        onChange(moveEdge(s, 'from', now, sourceRef.current.window));
      } else if (e.key === 'o' && now !== undefined) {
        onChange(moveEdge(s, 'to', now, sourceRef.current.window));
      } else if (e.key === ' ' && video) {
        if (video.paused) void video.play().catch(() => {});
        else video.pause();
      } else return;
      e.preventDefault();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [video, onChange]);

  const percent = (ms: number) => `${((ms - window.from) / span) * 100}%`;
  const thumbnails = Array.from({ length: THUMBNAILS }, (_, i) => {
    const at = window.from + (span * (i + 0.5)) / THUMBNAILS;
    return { at, url: source.thumbnailUrl(at) };
  });
  // 残っていない区間（タイムラインを暗くする）
  const missing = gaps(window, source.available ?? [window]);

  return (
    <div className="flex flex-col gap-2">
      <Timeline
        window={window}
        selection={selection}
        playhead={playhead}
        thumbnails={thumbnails}
        missing={missing}
        percent={percent}
        onChange={change}
      />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
        <button
          type="button"
          className="inline-flex items-center gap-1"
          aria-label={paused ? t('clip.editor.play') : t('clip.editor.pause')}
          onClick={() => {
            if (!video) return;
            if (video.paused) void video.play().catch(() => {});
            else video.pause();
          }}
        >
          {paused ? <Play className="size-4" /> : <Pause className="size-4" />}
        </button>
        <EdgeControl
          label={t('clip.editor.from')}
          value={beforeAnchor(selection.from, anchor)}
          onNudge={(delta) => setEdge('from', selection.from + delta)}
        />
        <EdgeControl
          label={t('clip.editor.to')}
          value={beforeAnchor(selection.to, anchor)}
          onNudge={(delta) => setEdge('to', selection.to + delta)}
        />
        <span className="font-medium tabular-nums">
          {t('clip.editor.length', { seconds: clipSeconds(selection.to - selection.from) })}
        </span>
      </div>
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          onClick={() => {
            const now = current();
            if (now !== undefined) onChange(moveEdge(selection, 'from', now, window));
          }}
        >
          {t('clip.editor.setFrom')}
        </button>
        <button
          type="button"
          onClick={() => {
            const now = current();
            if (now !== undefined) onChange(moveEdge(selection, 'to', now, window));
          }}
        >
          {t('clip.editor.setTo')}
        </button>
      </div>
    </div>
  );
};

/** 開始か終了の位置（押した位置からどれだけ前か）と、0.1 秒ずつ動かすボタン */
const EdgeControl = ({
  label,
  value,
  onNudge,
}: {
  label: string;
  value: string;
  onNudge: (delta: number) => void;
}) => (
  <span className="inline-flex items-center gap-1">
    <span className="text-muted-foreground">{label}</span>
    <button
      type="button"
      className="inline-flex size-7 items-center justify-center p-0"
      aria-label={t('clip.editor.earlier', { edge: label })}
      onClick={() => onNudge(-100)}
    >
      <ChevronLeft className="size-4" />
    </button>
    <span className="tabular-nums">{value}</span>
    <button
      type="button"
      className="inline-flex size-7 items-center justify-center p-0"
      aria-label={t('clip.editor.later', { edge: label })}
      onClick={() => onNudge(100)}
    >
      <ChevronRight className="size-4" />
    </button>
  </span>
);

/** window のうち available に含まれない区間 */
const gaps = (window: Span, available: readonly Span[]): Span[] => {
  const out: Span[] = [];
  let cursor = window.from;
  for (const r of [...available].sort((a, b) => a.from - b.from)) {
    if (r.from > cursor) out.push({ from: cursor, to: Math.min(r.from, window.to) });
    cursor = Math.max(cursor, r.to);
  }
  if (cursor < window.to) out.push({ from: cursor, to: window.to });
  return out.filter((g) => g.to > g.from);
};

type Drag = { kind: 'from' | 'to' | 'both'; startX: number; start: Span };

/**
 * タイムライン。縮小画像を並べ、選んだ範囲を枠で囲む。枠の両端のつまみで端を、枠の中をドラッグして範囲ごと動かす。
 * つまみはキーボードの矢印キーでも 0.1 秒ずつ（Shift で 1 秒ずつ）動かせる
 */
const Timeline = ({
  window,
  selection,
  playhead,
  thumbnails,
  missing,
  percent,
  onChange,
}: {
  window: Span;
  selection: Span;
  playhead: number | undefined;
  thumbnails: { at: number; url: string | undefined }[];
  missing: Span[];
  percent: (ms: number) => string;
  onChange: (next: Span, edge: 'from' | 'to' | 'both') => void;
}) => {
  const ref = useRef<HTMLFieldSetElement>(null);
  const drag = useRef<Drag>(undefined);
  const span = window.to - window.from;

  const msPerPixel = () => span / (ref.current?.getBoundingClientRect().width || 1);
  const onPointerDown = (kind: Drag['kind']) => (e: ReactPointerEvent) => {
    e.preventDefault();
    e.stopPropagation();
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    drag.current = { kind, startX: e.clientX, start: selection };
  };
  const onPointerMove = (e: ReactPointerEvent) => {
    const d = drag.current;
    if (!d) return;
    const delta = (e.clientX - d.startX) * msPerPixel();
    if (d.kind === 'both') onChange(moveSelection(d.start, delta, window), 'both');
    else onChange(moveEdge(d.start, d.kind, d.start[d.kind] + delta, window), d.kind);
  };
  const onPointerUp = () => {
    drag.current = undefined;
  };
  // 枠の外を押したら、そこを開始にする（長さはそのまま）
  const onTrackDown = (e: ReactPointerEvent) => {
    const rect = ref.current?.getBoundingClientRect();
    if (!rect) return;
    const at = window.from + ((e.clientX - rect.left) / rect.width) * span;
    onChange(moveSelection(selection, at - selection.from, window), 'both');
  };
  const onKey = (edge: 'from' | 'to') => (e: React.KeyboardEvent) => {
    const step = e.shiftKey ? 1000 : 100;
    let delta = 0;
    if (e.key === 'ArrowLeft') delta = -step;
    if (e.key === 'ArrowRight') delta = step;
    if (!delta) return;
    e.preventDefault();
    e.stopPropagation();
    onChange(moveEdge(selection, edge, selection[edge] + delta, window), edge);
  };

  return (
    <fieldset
      ref={ref}
      aria-label={t('clip.editor.timeline')}
      className="relative m-0 h-14 min-w-0 touch-none overflow-hidden rounded border-0 bg-black p-0 select-none"
      onPointerDown={onTrackDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
    >
      <div className="absolute inset-0 flex">
        {thumbnails.map((th) =>
          th.url ? (
            <img
              key={th.at}
              src={th.url}
              alt=""
              draggable={false}
              className="h-full min-w-0 flex-1 object-cover"
            />
          ) : (
            <span key={th.at} className="h-full min-w-0 flex-1" />
          ),
        )}
      </div>
      {missing.map((g) => (
        <div
          key={g.from}
          className="clip-timeline-missing absolute inset-y-0"
          style={{ left: percent(g.from), width: `${((g.to - g.from) / span) * 100}%` }}
        />
      ))}
      {/* 選んだ範囲の外を暗くする */}
      <div
        className="absolute inset-y-0 left-0 bg-black/55"
        style={{ width: percent(selection.from) }}
      />
      <div
        className="absolute inset-y-0 right-0 bg-black/55"
        style={{ left: percent(selection.to) }}
      />
      <div
        className="absolute inset-y-0 cursor-grab border-y-4 border-amber-400"
        style={{
          left: percent(selection.from),
          width: `${((selection.to - selection.from) / span) * 100}%`,
        }}
        onPointerDown={onPointerDown('both')}
      >
        <Handle edge="from" onPointerDown={onPointerDown('from')} onKeyDown={onKey('from')} />
        <Handle edge="to" onPointerDown={onPointerDown('to')} onKeyDown={onKey('to')} />
      </div>
      {playhead !== undefined && playhead >= window.from && playhead <= window.to && (
        <div
          className="pointer-events-none absolute inset-y-0 w-0.5 bg-white"
          style={{ left: percent(playhead) }}
        />
      )}
    </fieldset>
  );
};

const Handle = ({
  edge,
  onPointerDown,
  onKeyDown,
}: {
  edge: 'from' | 'to';
  onPointerDown: (e: ReactPointerEvent) => void;
  onKeyDown: (e: React.KeyboardEvent) => void;
}) => (
  <button
    type="button"
    aria-label={edge === 'from' ? t('clip.editor.from') : t('clip.editor.to')}
    className={cn(
      'absolute -inset-y-1 w-2.5 cursor-ew-resize border-0 bg-amber-400 p-0',
      edge === 'from' ? 'left-0' : 'right-0',
    )}
    onPointerDown={onPointerDown}
    onKeyDown={onKeyDown}
  />
);
