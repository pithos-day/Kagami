/**
 * 行の並べ替えドラッグの表示。掴んだ行の半透明のコピーをポインタに付いてこさせ、カーソルを掴んでいる形にする。
 * 少し動かすまでは出さない（クリックの手ぶれで出ないように）
 */
const START_DISTANCE_PX = 4;

export type RowDragGhost = {
  /** 表示を始めていれば true */
  move: (e: PointerEvent) => boolean;
  /** 置く位置が変わったときに、コピーの中の data-drag-position の要素を 1 から数えた位置にする */
  setPosition: (index: number) => void;
  remove: () => void;
};

/** コピーは押した時点で作る（並べ替えが始まると、同じ要素の中身が別の行に変わることがあるため） */
export const createRowDragGhost = (row: HTMLElement, down: PointerEvent): RowDragGhost => {
  const rect = row.getBoundingClientRect();
  const offsetX = down.clientX - rect.left;
  const offsetY = down.clientY - rect.top;
  const ghost = row.cloneNode(true) as HTMLElement;
  ghost.classList.add('row-drag-ghost');
  ghost.inert = true;
  ghost.removeAttribute('data-drag-row');
  ghost.style.width = `${rect.width}px`;
  // 同じ name の入力が増えると、元の行の選択が外れてしまう
  for (const input of ghost.querySelectorAll('input')) input.removeAttribute('name');

  let started = false;
  return {
    move: (e) => {
      if (!started) {
        if (Math.hypot(e.clientX - down.clientX, e.clientY - down.clientY) < START_DISTANCE_PX) {
          return false;
        }
        started = true;
        document.body.classList.add('row-dragging');
        document.body.append(ghost);
      }
      ghost.style.transform = `translate(${e.clientX - offsetX}px, ${e.clientY - offsetY}px)`;
      return true;
    },
    setPosition: (index) => {
      for (const el of ghost.querySelectorAll('[data-drag-position]')) {
        el.textContent = String(index + 1);
      }
    },
    remove: () => {
      document.body.classList.remove('row-dragging');
      ghost.remove();
    },
  };
};
