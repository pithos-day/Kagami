import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { clampPxPerMinute, guideZoomSetting, wheelZoomFactor, zoomedScrollTop } from './zoom.ts';

/** 縦幅を変えてから、この時間だけ操作がなければ保存する */
const SAVE_DELAY_MS = 500;

/** Safari の独自のピンチのイベント（macOS のトラックパッドと iOS） */
type GestureEvent = Event & { scale: number; clientY?: number };

/** 縦幅を変えたあと、描き直してから直すスクロール位置のもと */
type Pending = { scrollTop: number; anchorY: number; from: number };

/**
 * 番組表の縦幅（1 分あたりの高さ）。スクロール領域の上でのピンチと Ctrl+ホイールを、
 * ブラウザの拡大の代わりにこの縦幅の変更にする。指の間（ポインター）の時刻が動かないようにスクロールも直す。
 * ブラウザの拡大を止めるのはスクロール領域の上だけ（ほかの場所では今までどおり拡大できる）。
 * onZoomed はスクロールを直した直後（画面に出す前）に呼ぶ。描く範囲をここで合わせないと、
 * scroll イベントが届くまでの 1 フレームだけ古い範囲で描かれ、番組のない所が見えてチラつく
 */
export const useGuideZoom = (
  scrollRef: RefObject<HTMLDivElement | null>,
  onZoomed: () => void,
): number => {
  const [pxPerMinute, setPxPerMinute] = useState(guideZoomSetting.get);
  const onZoomedRef = useRef(onZoomed);
  onZoomedRef.current = onZoomed;
  /** 最後に描いた縦幅と、描く前に重なった操作の分も入れた縦幅 */
  const rendered = useRef(pxPerMinute);
  const target = useRef(pxPerMinute);
  const pending = useRef<Pending>(undefined);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;

    const zoomBy = (factor: number, clientY: number | undefined) => {
      const next = clampPxPerMinute(target.current * factor);
      if (next === target.current) return;
      target.current = next;
      const rect = el.getBoundingClientRect();
      const anchorY = (clientY ?? rect.top + rect.height / 2) - rect.top;
      // 描き直す前に操作が重なったときは、最後に描いた状態から直す
      pending.current = {
        scrollTop: pending.current?.scrollTop ?? el.scrollTop,
        from: pending.current?.from ?? rendered.current,
        anchorY,
      };
      setPxPerMinute(next);
    };

    // PC: Ctrl+ホイールとトラックパッドのピンチ（Chrome / Edge / Firefox は ctrlKey 付きの wheel で送ってくる）
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return;
      e.preventDefault();
      zoomBy(wheelZoomFactor(e.deltaY, e.deltaMode), e.clientY);
    };

    // スマホ: 2 本指の間の距離の変化。ブラウザの拡大は CSS の touch-action でも止めているが、
    // iOS などで効かないときのために、スクロールが始まる前なら touchmove も止める
    let pinchDistance: number | undefined;
    const pinch = (touches: TouchList) => {
      const [a, b] = [touches[0], touches[1]];
      return {
        distance: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY),
        y: (a.clientY + b.clientY) / 2,
      };
    };
    const onTouchStart = (e: TouchEvent) => {
      pinchDistance = e.touches.length === 2 ? pinch(e.touches).distance : undefined;
    };
    const onTouchMove = (e: TouchEvent) => {
      if (e.touches.length !== 2) return;
      if (e.cancelable) e.preventDefault();
      const { distance, y } = pinch(e.touches);
      if (pinchDistance && distance > 0) zoomBy(distance / pinchDistance, y);
      pinchDistance = distance;
    };
    const onTouchEnd = (e: TouchEvent) => {
      if (e.touches.length !== 2) pinchDistance = undefined;
    };

    // Safari: ピンチは独自の gesture* で届く。iOS では touch* でも届くので、そちらで扱っている間は使わない
    let gestureScale = 1;
    const onGestureStart = (e: Event) => {
      e.preventDefault();
      gestureScale = 1;
    };
    const onGestureChange = (e: Event) => {
      e.preventDefault();
      const { scale, clientY } = e as GestureEvent;
      if (pinchDistance !== undefined || !(scale > 0)) return;
      zoomBy(scale / gestureScale, clientY);
      gestureScale = scale;
    };
    const onGestureEnd = (e: Event) => e.preventDefault();

    const active = { passive: false };
    el.addEventListener('wheel', onWheel, active);
    el.addEventListener('touchstart', onTouchStart, { passive: true });
    el.addEventListener('touchmove', onTouchMove, active);
    el.addEventListener('touchend', onTouchEnd);
    el.addEventListener('touchcancel', onTouchEnd);
    el.addEventListener('gesturestart', onGestureStart, active);
    el.addEventListener('gesturechange', onGestureChange, active);
    el.addEventListener('gestureend', onGestureEnd, active);
    return () => {
      el.removeEventListener('wheel', onWheel);
      el.removeEventListener('touchstart', onTouchStart);
      el.removeEventListener('touchmove', onTouchMove);
      el.removeEventListener('touchend', onTouchEnd);
      el.removeEventListener('touchcancel', onTouchEnd);
      el.removeEventListener('gesturestart', onGestureStart);
      el.removeEventListener('gesturechange', onGestureChange);
      el.removeEventListener('gestureend', onGestureEnd);
    };
  }, [scrollRef]);

  // 新しい縦幅で描いたあと、画面に出す前にスクロール位置を直す（先に直すと、表がまだ短くて端で止まる）
  useLayoutEffect(() => {
    rendered.current = pxPerMinute;
    const el = scrollRef.current;
    const p = pending.current;
    pending.current = undefined;
    if (!el || !p) return;
    // 局名の行の高さ。時刻の列は局名の行のすぐ下から始まる
    const header = el.querySelector<HTMLElement>('.guide-hours')?.offsetTop ?? 0;
    el.scrollTop = zoomedScrollTop({ ...p, header, to: pxPerMinute });
    onZoomedRef.current();
  }, [pxPerMinute, scrollRef]);

  useEffect(() => {
    if (pxPerMinute === guideZoomSetting.get()) return;
    const id = setTimeout(() => guideZoomSetting.set(pxPerMinute), SAVE_DELAY_MS);
    return () => clearTimeout(id);
  }, [pxPerMinute]);

  return pxPerMinute;
};
