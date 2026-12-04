import { useSyncExternalStore } from 'react';

/**
 * スマホの視聴画面では、ヘッダーを隠してプレイヤーを画面の上いっぱいに出す。
 * プレイヤーを掴んで下にスワイプしたときだけヘッダーを出す（revealHeader）
 */
let revealed = false;
const listeners = new Set<() => void>();

const set = (next: boolean) => {
  if (revealed === next) return;
  revealed = next;
  for (const l of listeners) l();
};

const revealHeader = () => set(true);
export const concealHeader = () => set(false);

export const useHeaderRevealed = () =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => revealed,
    () => revealed,
  );

/** これだけ下にスワイプしたらヘッダーを出す（上なら隠す） */
const SWIPE_PX = 40;

/** プレイヤーの枠に付けるタッチの操作。下にスワイプでヘッダーを出し、上で隠す */
export const headerSwipeHandlers = () => {
  let startY: number | undefined;
  return {
    onTouchStart: (e: React.TouchEvent) => {
      startY = e.touches.length === 1 ? e.touches[0].clientY : undefined;
    },
    onTouchMove: (e: React.TouchEvent) => {
      if (startY === undefined) return;
      const dy = e.touches[0].clientY - startY;
      if (dy > SWIPE_PX) {
        revealHeader();
        startY = undefined;
      } else if (dy < -SWIPE_PX) {
        concealHeader();
        startY = undefined;
      }
    },
    onTouchEnd: () => {
      startY = undefined;
    },
  };
};
