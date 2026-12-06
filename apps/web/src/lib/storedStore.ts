import { useSyncExternalStore } from 'react';

/**
 * このブラウザに覚えておく設定。どこで変えても、読んでいるすべての画面に効く
 * （useStoredFlag はコンポーネントごとに値を持つので、同じ設定を複数の場所で読むときはこちらを使う）。
 * parse は保存された文字列（なければ null）から値を作る。壊れていれば既定にする
 */
export const createStoredStore = <T>(
  key: string,
  parse: (stored: string | null) => T,
  serialize: (value: T) => string = JSON.stringify,
) => {
  const read = () => {
    try {
      return parse(localStorage.getItem(key));
    } catch {
      return parse(null);
    }
  };
  let current = read();
  const listeners = new Set<() => void>();
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  };
  const get = () => current;
  const set = (next: T) => {
    current = next;
    try {
      localStorage.setItem(key, serialize(next));
    } catch {
      // 保存できなくても、このページの間は効く
    }
    for (const listener of listeners) listener();
  };
  const use = () => useSyncExternalStore(subscribe, get, get);
  return { get, set, use };
};

/** on / off の設定（保存の形は useStoredFlag と同じ 'on' / 'off'） */
export const createStoredFlag = (key: string, initial: boolean) =>
  createStoredStore(
    key,
    (stored) => (stored === null ? initial : stored === 'on'),
    (value) => (value ? 'on' : 'off'),
  );
