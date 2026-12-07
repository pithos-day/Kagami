import { useEffect, useSyncExternalStore } from 'react';
import { request } from '../../api/kagami/request.ts';

/**
 * 生 ID でコメントしたニコニコのユーザーの名前とアイコン（server がニコニコに問い合わせて取り次ぐ）。
 * 引いたものはこのページの間覚えておき、まだ引いていない ID だけをまとめて問い合わせる
 */

export type NicoUser = { name: string; icon?: string };

/** server が一度に引く数の上限（server の maxNicoUsers と同じ） */
const BATCH = 50;
/** 新しい ID が出てきてから問い合わせるまで（続けて出てきた分をまとめる） */
const DELAY_MS = 300;

// 引いた結果。引けなかった人は null
const users = new Map<string, NicoUser | null>();
const requested = new Set<string>();
const queue = new Set<string>();
let timer: ReturnType<typeof setTimeout> | undefined;
let snapshot = new Map(users);
const listeners = new Set<() => void>();

const notify = () => {
  snapshot = new Map(users);
  for (const l of listeners) l();
};

const flush = async () => {
  timer = undefined;
  const ids = [...queue];
  queue.clear();
  for (let i = 0; i < ids.length; i += BATCH) {
    const batch = ids.slice(i, i + BATCH);
    try {
      const res = await request<{ users: Record<string, NicoUser> }>(
        `/api/kagami/jikkyo/users?ids=${batch.join(',')}`,
      );
      for (const id of batch) users.set(id, res.users[id] ?? null);
    } catch {
      // 引けなければ ID だけ出す。次に出てきたときに引き直す
      for (const id of batch) requested.delete(id);
    }
    notify();
  }
};

const want = (ids: readonly string[]) => {
  for (const id of ids) {
    if (requested.has(id)) continue;
    requested.add(id);
    queue.add(id);
  }
  if (queue.size > 0 && timer === undefined) timer = setTimeout(() => void flush(), DELAY_MS);
};

/** ids（数字のニコニコのユーザー ID）の名前とアイコン。enabled でなければ問い合わせない */
export const useNicoUsers = (ids: readonly string[], enabled: boolean) => {
  const key = enabled ? ids.join(',') : '';
  useEffect(() => {
    if (key) want(key.split(','));
  }, [key]);
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => snapshot,
    () => snapshot,
  );
};
