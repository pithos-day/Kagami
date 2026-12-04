import { type RefObject, useEffect, useRef, useState, useSyncExternalStore } from 'react';

/** これより狭い画面（スマホ）だけヘッダーを隠す */
const NARROW_QUERY = '(max-width: 40rem)';
/** これだけ続けて動いたら、隠す・出す */
const THRESHOLD = 8;
/** 隠す・出すの切り替えの間（CSS の transition と同じ）。この間のスクロールは数えない */
const TRANSITION_MS = 250;

/**
 * 下にスクロールしたら true、上にスクロールしたら false。
 * スクロールするのは window ではなく scroller（.app-main とその中の要素）
 */
export const useHideOnScroll = (
  scroller: RefObject<HTMLElement | null>,
  /** 下にスクロールするたびに呼ぶ（視聴画面で、出したヘッダーを隠すのに使う） */
  onScrollDown?: () => void,
) => {
  const [hidden, setHidden] = useState(false);
  const onScrollDownRef = useRef(onScrollDown);
  onScrollDownRef.current = onScrollDown;

  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const narrow = matchMedia(NARROW_QUERY);
    const last = new WeakMap<EventTarget, number>();
    let current = false;
    let lockedUntil = 0;

    const set = (next: boolean) => {
      if (next === current) return;
      current = next;
      // ヘッダーが隠れると scroller が伸びて、一番下ではスクロール位置が戻る。その動きで出し直さない
      lockedUntil = performance.now() + TRANSITION_MS;
      setHidden(next);
    };

    const onScroll = (e: Event) => {
      const target = e.target;
      if (!(target instanceof HTMLElement)) return;
      const top = target.scrollTop;
      const prev = last.get(target);
      last.set(target, top);
      if (!narrow.matches) return set(false);
      if (prev !== undefined && top - prev > THRESHOLD) onScrollDownRef.current?.();
      if (prev === undefined || performance.now() < lockedUntil) return;
      if (top <= 0) return set(false);
      const delta = top - prev;
      if (delta > THRESHOLD) set(true);
      else if (delta < -THRESHOLD) set(false);
    };
    const onResize = () => {
      if (!narrow.matches) set(false);
    };

    // 番組表のように中の要素がスクロールする画面もあるので、capture で拾う
    el.addEventListener('scroll', onScroll, { capture: true, passive: true });
    narrow.addEventListener('change', onResize);
    return () => {
      el.removeEventListener('scroll', onScroll, { capture: true });
      narrow.removeEventListener('change', onResize);
    };
  }, [scroller]);

  return hidden;
};

/** スマホの幅のとき true */
export const useNarrow = () =>
  useSyncExternalStore(
    (l) => {
      const q = matchMedia(NARROW_QUERY);
      q.addEventListener('change', l);
      return () => q.removeEventListener('change', l);
    },
    () => matchMedia(NARROW_QUERY).matches,
    () => false,
  );
