import { useSyncExternalStore } from 'react';
import { type FlagKey, settingDefaults } from './settingDefaults.ts';

/** アカウントにも保存する設定（preferenceSync が server と同期する） */
type SyncedStore = {
  key: string;
  /** いまの値 */
  get: () => unknown;
  /** server の値で置き換える（ブラウザにも保存する。server には送り返さない）。null なら既定に戻す */
  applyRemote: (stored: string | null) => void;
};

const synced = new Map<string, SyncedStore>();
let onLocalChange: ((key: string, stored: string) => void) | undefined;

/** アカウントにも保存する設定の一覧 */
export const syncedStores = () => [...synced.values()];

/** アカウントにも保存する設定を、この画面で変えたときに呼ぶ処理を決める */
export const setSyncedChangeListener = (listener: typeof onLocalChange) => {
  onLocalChange = listener;
};

/**
 * このブラウザに覚えておく設定。どこで変えても、読んでいるすべての画面に効く
 * （useStoredFlag はコンポーネントごとに値を持つので、同じ設定を複数の場所で読むときはこちらを使う）。
 * parse は保存された文字列（なければ null）から値を作る。壊れていれば既定にする。
 * sync なら、アカウントにも保存して、ほかの端末と同じ設定にする（ブラウザの値はすぐ描くための控え）
 */
export const createStoredStore = <T>(
  key: string,
  parse: (stored: string | null) => T,
  serialize: (value: T) => string = JSON.stringify,
  { sync = false }: { sync?: boolean } = {},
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
  const store = (next: T, stored: string | null) => {
    current = next;
    try {
      if (stored === null) localStorage.removeItem(key);
      else localStorage.setItem(key, stored);
    } catch {
      // 保存できなくても、このページの間は効く
    }
    for (const listener of listeners) listener();
  };
  const set = (next: T) => {
    const stored = serialize(next);
    store(next, stored);
    if (sync) onLocalChange?.(key, stored);
  };
  /** 外から決まった値（server の値、TV の外観設定）で置き換える。送り返さない。null なら既定に戻す */
  const applyRemote = (stored: string | null) => store(parse(stored), stored);
  if (sync) synced.set(key, { key, get, applyRemote });
  const use = () => useSyncExternalStore(subscribe, get, get);
  return { key, get, set, use, subscribe, parse, serialize, applyRemote };
};

/** createStoredStore で作った設定 */
export type StoredStore<T> = ReturnType<typeof createStoredStore<T>>;

/** on / off の設定（保存の形は useStoredFlag と同じ 'on' / 'off'）。既定は settingDefaults の値 */
export const createStoredFlag = (key: FlagKey, options?: { sync?: boolean }) =>
  createStoredStore(
    key,
    (stored) => (stored === null ? settingDefaults[key] : stored === 'on'),
    (value) => (value ? 'on' : 'off'),
    options,
  );
