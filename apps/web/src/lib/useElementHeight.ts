import { useEffect, useState } from 'react';

/**
 * 要素の高さ（px）。大きさが変わるたびに測り直す。まだ測れていなければ 0。
 * 返した ref を要素に付ける（後から出てくる要素でも測れるよう、callback ref にする）
 */
export const useElementHeight = () => {
  const [element, setElement] = useState<HTMLElement | null>(null);
  const [height, setHeight] = useState(0);
  useEffect(() => {
    if (!element) return;
    const observer = new ResizeObserver(() => setHeight(element.getBoundingClientRect().height));
    observer.observe(element);
    return () => observer.disconnect();
  }, [element]);
  return [setElement, height] as const;
};
