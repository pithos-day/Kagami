import { type RefObject, useEffect, useState } from 'react';

/** スマホとみなす画面の幅。これより狭い画面だけ、ヘッダーを隠し、リモコンへのバーを出す（index.css の 40rem と同じ） */
export const NARROW_QUERY = '(max-width: 40rem)';
/** これだけ続けて動いたら、隠す・出す */
const THRESHOLD = 8;
/** 隠す・出すの切り替えの間（CSS の transition と同じ）。この間のスクロールは数えない */
const TRANSITION_MS = 250;

/**
 * 下にスクロールしたら true、上にスクロールしたら false。
 * スクロールするのは window ではなく scroller（.app-main とその中の要素）
 */
export const useHideOnScroll = (scroller: RefObject<HTMLElement | null>) => {
  const [hidden, setHidden] = useState(false);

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
