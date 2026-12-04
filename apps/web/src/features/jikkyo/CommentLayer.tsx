import { useEffect, useRef } from 'react';
import type { Media } from '../player/HlsVideo.tsx';
import { wallTimeAt } from '../player/timeline.ts';
import { useFragments } from '../player/useFragments.ts';
import type { CommentPosition, CommentSize } from './command.ts';
import { connectJikkyo, type JikkyoComment } from './socket.ts';

type Props = {
  media: Media;
  /** NX-Jikkyo の実況チャンネル（jk1 など） */
  jikkyoId: string;
};

/** 流れるコメントが画面を横切る時間 */
const SCROLL_MS = 5000;
/** 上・下に固定するコメントを出しておく時間 */
const FIXED_MS = 3000;
/** 画面の高さを何行に分けるか（中くらいのコメントの行数） */
const ROWS = 12;
const SIZE_SCALE: Record<CommentSize, number> = { big: 1.4, medium: 1, small: 0.7 };
/** 一度に出すコメントの上限（多すぎると映像が見えなくなり、描画も重くなる） */
const MAX_ON_SCREEN = 120;
/** 再生位置がこれ以上飛んだら、シークとみなして間のコメントを出さない */
const JUMP_MS = 5000;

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
 * コメントは投稿された時刻で、映像の放送時刻（PROGRAM-DATE-TIME）に合わせて出すので、
 * 配信の遅れや巻き戻しにも合う
 */
export const CommentLayer = ({ media, jikkyoId }: Props) => {
  const { video, hls } = media;
  const fragments = useFragments(hls);
  const fragmentsRef = useRef(fragments);
  fragmentsRef.current = fragments;
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const comments: JikkyoComment[] = [];
    const disconnect = connectJikkyo(jikkyoId, comments);
    const shown = new Set<Shown>();
    const lanes: Record<CommentPosition, Lane[]> = { naka: [], ue: [], shita: [] };
    // 一時停止中は進まない時計。コメントの重なりの計算に使う
    let clock = 0;
    let lastFrame = performance.now();
    let lastWall: number | undefined;
    let frame = 0;

    // 放送時刻。hls.js がなければ（Safari のネイティブ再生）最新からの遅れで見積もる
    const wallNow = () => {
      const at = wallTimeAt(fragmentsRef.current, video.currentTime);
      if (at !== undefined) return at;
      const seekable = video.seekable;
      if (seekable.length === 0) return undefined;
      return Date.now() - (seekable.end(seekable.length - 1) - video.currentTime) * 1000;
    };

    const clear = () => {
      for (const s of shown) s.el.remove();
      shown.clear();
      lanes.naka = [];
      lanes.ue = [];
      lanes.shita = [];
    };

    const pickLane = (position: CommentPosition, speed: number, rowCount: number) => {
      const list = lanes[position];
      for (let i = 0; i < rowCount; i++) {
        const lane = list[i];
        if (!lane) return i;
        if (position !== 'naka') {
          if (lane.until <= clock) return i;
          continue;
        }
        // 前のコメントの後ろ端が画面に入りきっていて、追いつかないなら同じ行に流せる
        const entered = clock - lane.start >= lane.width / lane.speed;
        const viewWidth = root.clientWidth;
        const prevLeaves = lane.start + (viewWidth + lane.width) / lane.speed;
        const reachesLeft = clock + viewWidth / speed;
        if (entered && reachesLeft >= prevLeaves) return i;
      }
      return undefined;
    };

    const show = (comment: JikkyoComment) => {
      if (shown.size >= MAX_ON_SCREEN) return;
      const width = root.clientWidth;
      const height = root.clientHeight;
      if (width === 0 || height === 0) return;
      const rowHeight = height / ROWS;
      const fontSize = rowHeight * 0.8 * SIZE_SCALE[comment.style.size];
      const { position } = comment.style;

      const el = document.createElement('span');
      el.textContent = comment.text;
      el.className = 'jikkyo-comment';
      el.style.fontSize = `${fontSize}px`;
      el.style.color = comment.style.color;
      root.append(el);
      const textWidth = el.offsetWidth;
      const textHeight = el.offsetHeight;
      const rowCount = Math.max(1, Math.floor(height / textHeight));
      const speed = (width + textWidth) / SCROLL_MS;
      const lane = pickLane(position, speed, rowCount);
      if (lane === undefined) {
        el.remove();
        return;
      }

      lanes[position][lane] = { start: clock, width: textWidth, speed, until: clock + FIXED_MS };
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
      const entry = { el, animation };
      shown.add(entry);
      animation.onfinish = () => {
        el.remove();
        shown.delete(entry);
      };
    };

    const tick = (now: number) => {
      frame = requestAnimationFrame(tick);
      const playing = !video.paused && !video.seeking;
      if (playing) clock += now - lastFrame;
      lastFrame = now;
      for (const s of shown) {
        if (playing && s.animation.playState === 'paused') s.animation.play();
        if (!playing && s.animation.playState === 'running') s.animation.pause();
      }
      if (!playing) return;

      const wall = wallNow();
      if (wall === undefined) return;
      if (lastWall === undefined || wall < lastWall || wall - lastWall > JUMP_MS) {
        // 最初とシークしたあとは、そこから先のコメントだけ出す
        if (lastWall !== undefined) clear();
        lastWall = wall;
        return;
      }
      // 前の描画からこの描画までに投稿されたコメントを出す
      for (let i = firstAfter(comments, lastWall); i < comments.length; i++) {
        if (comments[i].at > wall) break;
        show(comments[i]);
      }
      lastWall = wall;
    };
    frame = requestAnimationFrame(tick);

    return () => {
      cancelAnimationFrame(frame);
      disconnect();
      clear();
    };
  }, [jikkyoId, video]);

  return (
    <div
      ref={rootRef}
      aria-hidden
      className="pointer-events-none absolute inset-0 overflow-hidden"
    />
  );
};
