import { type DependencyList, useEffect, useRef } from 'react';
import type { Captions } from './captions.ts';

/**
 * attach で付けた字幕を、deps が変わるまで video に重ねておく。表示の切り替え（visible）では付け直さない
 * - attach: 字幕を付ける。undefined を返したら付けない
 * - ignoreErrors: 字幕を付けられなくてもエラーにしない（再生は続ける）
 */
export const useCaptionsLayer = ({
  attach,
  deps,
  visible,
  ignoreErrors = false,
}: {
  attach: () => Promise<Captions> | undefined;
  deps: DependencyList;
  visible: boolean;
  ignoreErrors?: boolean;
}) => {
  const captionsRef = useRef<Captions>(undefined);
  const visibleRef = useRef(visible);

  useEffect(() => {
    const attaching = attach();
    if (!attaching) return;
    let cancelled = false;
    const attached = attaching.then((captions) => {
      if (cancelled) {
        captions.destroy();
        return;
      }
      captions.setVisible(visibleRef.current);
      captionsRef.current = captions;
    });
    if (ignoreErrors) void attached.catch(() => {});
    return () => {
      cancelled = true;
      captionsRef.current?.destroy();
      captionsRef.current = undefined;
    };
    // biome-ignore lint/correctness/useExhaustiveDependencies: attach は呼ぶ側の deps が変わったときだけ呼び直す
  }, deps);

  useEffect(() => {
    visibleRef.current = visible;
    captionsRef.current?.setVisible(visible);
  }, [visible]);
};
