import { type DependencyList, useEffect, useRef } from 'react';
import type { Captions } from './captions.ts';

/**
 * attach で付けた字幕を、deps が変わるまで video に重ねておく。表示の切り替え（visible）では付け直さない。
 * 字幕を付けられなくても再生は続け、原因は console に残す
 * - attach: 字幕を付ける。undefined を返したら付けない
 */
export const useCaptionsLayer = ({
  attach,
  deps,
  visible,
}: {
  attach: () => Promise<Captions> | undefined;
  deps: DependencyList;
  visible: boolean;
}) => {
  const captionsRef = useRef<Captions>(undefined);
  const visibleRef = useRef(visible);

  useEffect(() => {
    const attaching = attach();
    if (!attaching) return;
    let cancelled = false;
    void attaching
      .then((captions) => {
        if (cancelled) {
          captions.destroy();
          return;
        }
        captions.setVisible(visibleRef.current);
        captionsRef.current = captions;
      })
      .catch((error: unknown) => {
        console.warn('字幕を表示できません', error);
      });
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
