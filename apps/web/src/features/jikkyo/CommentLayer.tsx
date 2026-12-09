import { useEffect, useRef } from 'react';
import { usePlayerView } from '../player/pip.tsx';
import { VIDEO_OVERLAY_ATTR } from '../player/videoOverlay.ts';
import type { CommentPosition, CommentSize } from './command.ts';
import { getCommentAppearance, useCommentAppearance } from './commentStyle.ts';
import type { JikkyoComment } from './socket.ts';
import { wallStep } from './wallStep.ts';

type Props = {
  video: HTMLVideoElement;
  /** 投稿時刻の順に並んだコメント。ライブでは受信するたびに増える（同じ配列に足していく） */
  comments: readonly JikkyoComment[];
  /** いま映っている場面の放送時刻（ミリ秒）。分からなければ undefined */
  wallTime: () => number | undefined;
};

/** 流れるコメントが画面を横切る時間 */
const SCROLL_MS = 5000;
/** 上・下に固定するコメントを出しておく時間 */
const FIXED_MS = 3000;
/** 画面の高さを何行に分けるか（中くらいのコメントの行数） */
const ROWS = 12;
/** 色の指定を出さないときの色（指定のないコメントと同じ白） */
const DEFAULT_COLOR = '#ffffff';
const SIZE_SCALE: Record<CommentSize, number> = { big: 1.4, medium: 1, small: 0.7 };
/** 一度に出すコメントの上限（多すぎると映像が見えなくなり、描画も重くなる） */
const MAX_ON_SCREEN = 120;

type Lane = {
  /** 流れるコメント: 最後のコメントの出始めの時刻・幅・速さ */
  start: number;
  width: number;
  speed: number;
  /** 上・下のコメント: この時刻まで埋まっている */
  until: number;
};

type Shown = { el: HTMLElement; animation: Animation };

/** 時刻順のコメントのうち、time より後に投稿された最初のもの */
const firstAfter = (comments: readonly JikkyoComment[], time: number) => {
  let lo = 0;
  let hi = comments.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (comments[mid].at <= time) lo = mid + 1;
    else hi = mid;
  }
  return lo;
};

/**
 * ニコニコ実況のコメントを映像に重ねて流す。
 * コメントは投稿された時刻で、映像の放送時刻に合わせて出すので、配信の遅れや巻き戻し、録画にも合う
 */
export const CommentLayer = ({ video, comments, wallTime }: Props) => {
  const rootRef = useRef<HTMLDivElement>(null);
  const wallTimeRef = useRef(wallTime);
  wallTimeRef.current = wallTime;
  const { opacity } = useCommentAppearance();
  // ピクチャー イン ピクチャーの小窓に出しているときは、小窓の描画に合わせる
  // （元のタブを隠すとそちらの requestAnimationFrame は止まる）
  const view = usePlayerView();

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const shown = new Set<Shown>();
    const lanes: Record<CommentPosition, Lane[]> = { naka: [], ue: [], shita: [] };
    // 一時停止中は進まない時計。コメントの重なりの計算に使う
    let clock = 0;
    let lastFrame = performance.now();
    let lastWall: number | undefined;
    let frame = 0;

    const clear = () => {
      for (const s of shown) s.el.remove();
      shown.clear();
      lanes.naka = [];
      lanes.ue = [];
      lanes.shita = [];
    };

    const pickLane = (position: CommentPosition, speed: number, rowCount: number, at: number) => {
      const list = lanes[position];
      for (let i = 0; i < rowCount; i++) {
        const lane = list[i];
        if (!lane) return i;
        if (position !== 'naka') {
          if (lane.until <= at) return i;
          continue;
        }
        // 前のコメントの後ろ端が画面に入りきっていて、追いつかないなら同じ行に流せる
        const entered = at - lane.start >= lane.width / lane.speed;
        const viewWidth = root.clientWidth;
        const prevLeaves = lane.start + (viewWidth + lane.width) / lane.speed;
        const reachesLeft = at + viewWidth / speed;
        if (entered && reachesLeft >= prevLeaves) return i;
      }
      return undefined;
    };

    /** elapsed: 投稿からの経過（ミリ秒）。シークしたあとは、流れている途中のはずのコメントを途中から出す */
    const show = (comment: JikkyoComment, elapsed = 0) => {
      if (shown.size >= MAX_ON_SCREEN) return;
      const appearance = getCommentAppearance();
      // 外観設定で位置の指定を切っていれば、上・下に固定するコメントも流す
      const position: CommentPosition = appearance.positions ? comment.style.position : 'naka';
      const lifetime = position === 'naka' ? SCROLL_MS : FIXED_MS;
      if (elapsed >= lifetime) return;
      const width = root.clientWidth;
      const height = root.clientHeight;
      if (width === 0 || height === 0) return;
      const rowHeight = height / ROWS;
      // 外観設定で色・大きさの指定を切っていれば、白・標準の大きさで出す
      const sizeScale = appearance.sizes ? SIZE_SCALE[comment.style.size] : 1;
      const fontSize = rowHeight * 0.8 * sizeScale * appearance.scale;

      const el = root.ownerDocument.createElement('span');
      el.textContent = comment.text;
      el.className = 'jikkyo-comment';
      el.style.fontSize = `${fontSize}px`;
      el.style.color = appearance.colors ? comment.style.color : DEFAULT_COLOR;
      root.append(el);
      const textWidth = el.offsetWidth;
      const textHeight = el.offsetHeight;
      const rowCount = Math.max(1, Math.floor(height / textHeight));
      const speed = (width + textWidth) / SCROLL_MS;
      // 途中から出すコメントは、本来の出始めの時刻で行を選ぶ
      const start = clock - elapsed;
      const lane = pickLane(position, speed, rowCount, start);
      if (lane === undefined) {
        el.remove();
        return;
      }

      lanes[position][lane] = { start, width: textWidth, speed, until: start + FIXED_MS };
      const top = position === 'shita' ? height - (lane + 1) * textHeight : lane * textHeight;
      el.style.top = `${top}px`;
      const animation =
        position === 'naka'
          ? el.animate(
              [
                { transform: `translateX(${width}px)` },
                { transform: `translateX(${-textWidth}px)` },
              ],
              { duration: SCROLL_MS, easing: 'linear' },
            )
          : el.animate([{ opacity: 1 }, { opacity: 1 }], { duration: FIXED_MS });
      if (position !== 'naka') el.style.left = `${(width - textWidth) / 2}px`;
      if (elapsed > 0) animation.currentTime = elapsed;
      const entry = { el, animation };
      shown.add(entry);
      animation.onfinish = () => {
        el.remove();
        shown.delete(entry);
      };
    };

    /** 放送時刻 wall の時点で画面を流れている途中のはずのコメントを、途中から出す */
    const showInFlight = (wall: number) => {
      for (let i = firstAfter(comments, wall - SCROLL_MS); i < comments.length; i++) {
        if (comments[i].at > wall) break;
        show(comments[i], wall - comments[i].at);
      }
    };

    const tick = (now: number) => {
      frame = view.requestAnimationFrame(tick);
      const playing = !video.paused && !video.seeking;
      if (playing) clock += now - lastFrame;
      lastFrame = now;
      for (const s of shown) {
        if (playing && s.animation.playState === 'paused') s.animation.play();
        if (!playing && s.animation.playState === 'running') s.animation.pause();
      }
      if (!playing) return;

      const wall = wallTimeRef.current();
      if (wall === undefined) return;
      const step = wallStep(lastWall, wall);
      if (step === 'start') {
        // 最初とシークしたあとは、その時点で画面を流れている途中のはずのコメントを途中から出す
        if (lastWall !== undefined) clear();
        showInFlight(wall);
        lastWall = wall;
        return;
      }
      if (step === 'hold' || lastWall === undefined) return;
      // 前の描画からこの描画までに投稿されたコメントを出す。
      // タブを隠していると描画が止まり、戻ったときに数秒分がまとめて来るので、
      // 投稿からの経過の分だけ進めて出し、一斉に右端から流れないようにする
      for (let i = firstAfter(comments, lastWall); i < comments.length; i++) {
        if (comments[i].at > wall) break;
        show(comments[i], wall - comments[i].at);
      }
      lastWall = wall;
    };
    frame = view.requestAnimationFrame(tick);

    // 文字の大きさと位置は出したときの画面の大きさで決めているので、
    // フルスクリーンの切り替えなどで大きさが変わったら、流れているコメントを出し直す
    let lastSize = { width: root.clientWidth, height: root.clientHeight };
    const observer = new view.ResizeObserver(() => {
      const size = { width: root.clientWidth, height: root.clientHeight };
      if (size.width === lastSize.width && size.height === lastSize.height) return;
      lastSize = size;
      if (lastWall === undefined) return;
      clear();
      showInFlight(lastWall);
    });
    observer.observe(root);

    return () => {
      observer.disconnect();
      view.cancelAnimationFrame(frame);
      clear();
    };
  }, [comments, video, view]);

  return (
    <div
      ref={rootRef}
      aria-hidden
      // データ放送で映像を縮めたとき、映像と一緒に動かす
      {...{ [VIDEO_OVERLAY_ATTR]: '' }}
      className="pointer-events-none absolute inset-0 overflow-hidden"
      style={{ opacity }}
    />
  );
};
