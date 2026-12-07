import { type RefObject, useEffect, useLayoutEffect, useRef } from 'react';
import { useLocation, useNavigationType } from 'react-router';

const STORAGE_KEY = 'kagami:scroll-positions';
/** 覚えておく履歴の数。古いものから捨てる */
const MAX_ENTRIES = 100;
/** 戻ったときに、中身が伸びて元の位置まで届くのを待つ長さ */
const RESTORE_TIMEOUT_MS = 5000;

const loadPositions = (): Map<string, number> => {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY);
    if (raw) return new Map(JSON.parse(raw) as [string, number][]);
  } catch {
    // 読めなければ覚えていないものとして扱う
  }
  return new Map();
};

const savePositions = (positions: Map<string, number>) => {
  try {
    sessionStorage.setItem(STORAGE_KEY, JSON.stringify([...positions]));
  } catch {
    // 保存できなくても、このタブを開いている間はメモリの値で戻せる
  }
};

/**
 * scroller（.app-main）のスクロール位置を履歴ごとに覚え、戻る・進むで開き直したときに戻す。
 * ブラウザや React Router の ScrollRestoration は window しか戻さないので、自前で行う。
 * - 戻る・進む（POP）: 覚えている位置に戻す。中身がまだ短ければ、伸びるのを待ってから戻す
 *   （スクロールしていなかった履歴は一番上）
 * - リンクで移った（PUSH）: 一番上から見せる
 * - URL の置き換え（REPLACE。検索語を ?q= に書くときなど）: 位置を変えない
 */
export const useScrollRestoration = (scroller: RefObject<HTMLElement | null>) => {
  const location = useLocation();
  const navigationType = useNavigationType();
  const positions = useRef<Map<string, number>>(null);
  positions.current ??= loadPositions();
  const keyRef = useRef(location.key);

  // スクロールするたびに、いまの履歴の位置として覚える（scroll は非同期に届くので、移る前の値が残る）
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const map = positions.current;
    if (!map) return;
    const onScroll = () => {
      // 最初に開いた履歴は、どのタブでも key が 'default' になり見分けられないので覚えない
      if (keyRef.current === 'default') return;
      map.delete(keyRef.current);
      map.set(keyRef.current, el.scrollTop);
      if (map.size > MAX_ENTRIES) {
        const oldest = map.keys().next().value;
        if (oldest !== undefined) map.delete(oldest);
      }
    };
    const onPageHide = () => savePositions(map);
    el.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('pagehide', onPageHide);
    return () => {
      el.removeEventListener('scroll', onScroll);
      window.removeEventListener('pagehide', onPageHide);
    };
  }, [scroller]);

  // 描いた直後（画面に出る前）に位置を決める
  useLayoutEffect(() => {
    const el = scroller.current;
    const map = positions.current;
    if (!el || !map) return;
    keyRef.current = location.key;
    savePositions(map);

    if (navigationType === 'REPLACE') return;
    // 一度もスクロールしなかった履歴は覚えていないので、一番上に戻す
    const target = navigationType === 'POP' ? (map.get(location.key) ?? 0) : 0;

    el.scrollTop = target;
    if (el.scrollTop >= target - 1) return;

    // 一覧の読み込みが終わるまでは中身が短く、元の位置まで届かない。伸びるたびに戻し直す
    const content = el.firstElementChild ?? el;
    const observer = new ResizeObserver(() => {
      el.scrollTop = target;
      if (el.scrollTop >= target - 1) stop();
    });
    // 待っている間に自分でスクロールし始めたら、戻すのをやめる
    const stop = () => {
      observer.disconnect();
      clearTimeout(timer);
      for (const type of ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const) {
        el.removeEventListener(type, stop);
      }
    };
    const timer = setTimeout(stop, RESTORE_TIMEOUT_MS);
    for (const type of ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const) {
      el.addEventListener(type, stop, { passive: true });
    }
    observer.observe(content);
    return stop;
  }, [location.key, navigationType, scroller]);
};
