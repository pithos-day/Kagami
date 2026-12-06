import { useEffect, useRef, useState } from 'react';
import { deleteHistory, type HistoryEntry } from '../../api/kagami/history.ts';

/** 削除してから「元に戻す」を押せる時間 */
const UNDO_MS = 5000;

/**
 * 履歴の削除を少し待ってから送る。待っている間は一覧から隠し、「元に戻す」で取り消せる。
 * ページを離れるときは、待っている削除をすぐ送る
 */
export const usePendingDeletes = () => {
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  /** 最後に削除した履歴（「元に戻す」の対象） */
  const [last, setLast] = useState<HistoryEntry>();

  const show = (id: string) =>
    setHidden((prev) => {
      const next = new Set(prev);
      next.delete(id);
      return next;
    });

  const commit = (id: string) => {
    clearTimeout(timers.current.get(id));
    timers.current.delete(id);
    // 消せなかったら一覧に戻す
    void deleteHistory(id).then((ok) => {
      if (!ok) show(id);
    });
  };

  const remove = (entry: HistoryEntry) => {
    setHidden((prev) => new Set(prev).add(entry.id));
    setLast(entry);
    timers.current.set(
      entry.id,
      setTimeout(() => {
        commit(entry.id);
        setLast((current) => (current?.id === entry.id ? undefined : current));
      }, UNDO_MS),
    );
  };

  const undo = () => {
    if (!last) return;
    clearTimeout(timers.current.get(last.id));
    timers.current.delete(last.id);
    show(last.id);
    setLast(undefined);
  };

  const dismiss = () => setLast(undefined);

  // biome-ignore lint/correctness/useExhaustiveDependencies: 待っている削除は timers から読むので、付け直さない
  useEffect(() => {
    const flush = () => {
      for (const id of [...timers.current.keys()]) commit(id);
    };
    window.addEventListener('pagehide', flush);
    return () => {
      window.removeEventListener('pagehide', flush);
      flush();
    };
  }, []);

  return { hidden, last, remove, undo, dismiss };
};
