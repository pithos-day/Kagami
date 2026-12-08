import { type PointerEvent as ReactPointerEvent, useEffect, useRef, useState } from 'react';
import { createRowDragGhost } from '../../lib/dragGhost.ts';
import { dropIndex } from '../../lib/ruleOrder.ts';

/** 掴んでいる行の、もとの位置（from）といまの位置（at） */
export type RowDrag = { from: number; at: number };

/**
 * 一覧の行をドラッグで並べ替える。掴む部分の onPointerDown に start を渡す。
 * ドラッグ中は drag の並びで表示し（掴んだ行は隠す）、離したときに onDrop(from, to) を呼ぶ。
 * ファイルのドロップなどと混ざらないよう、HTML5 のドラッグではなくポインタで扱う。
 * 行の要素には data-drag-row を付け、list の中から位置を測る。
 * 行の中の番号の要素に data-drag-position を付けると、ドラッグ中の像の番号も置く位置に合わせて変わる
 */
export const useRowDrag = (onDrop: (from: number, to: number) => void) => {
  const [drag, setDrag] = useState<RowDrag>();
  const cleanup = useRef<() => void>(undefined);
  useEffect(() => () => cleanup.current?.(), []);

  const start = (list: HTMLElement, index: number, down: ReactPointerEvent<HTMLElement>) => {
    if (down.button !== 0) return;
    const row = down.currentTarget.closest<HTMLElement>('[data-drag-row]');
    if (!row) return;
    down.preventDefault();
    const ghost = createRowDragGhost(row, down.nativeEvent);
    let at = index;
    let started = false;
    const onMove = (e: PointerEvent) => {
      if (!ghost.move(e)) return;
      started = true;
      const mids = [...list.querySelectorAll<HTMLElement>('[data-drag-row]')].map((el) => {
        const r = el.getBoundingClientRect();
        return r.top + r.height / 2;
      });
      at = dropIndex(mids, at, e.clientY);
      ghost.setPosition(at);
      setDrag({ from: index, at });
    };
    const stop = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onCancel);
      ghost.remove();
      cleanup.current = undefined;
      setDrag(undefined);
    };
    const onUp = () => {
      stop();
      if (started && at !== index) onDrop(index, at);
    };
    const onCancel = () => stop();
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onCancel);
    cleanup.current = stop;
  };

  return { drag, start };
};
