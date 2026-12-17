/**
 * 表示の設定（テーマ、字幕や実況コメントなど）をアカウントと同期する。
 * - 開いた直後はブラウザに残した値で描き、server から読めたら server の値で置き換える
 * - server にまだない項目は、ブラウザの値を送って引き継ぐ
 * - この画面で変えた値はすぐ効かせ、少し待ってから server に送る（スライダーを動かす間に何度も送らない）
 * - 送れなければブラウザの値のまま使い、失敗を知らせる。次に読んだときは server の値に戻る
 * - タブに戻ってきたときにも読み直し、ほかの端末で変えた値を反映する
 */

import { useSyncExternalStore } from 'react';
import { fetchPreferences, putPreference } from '../api/kagami/preferences.ts';
import { setSyncedChangeListener, syncedStores } from './storedStore.ts';

/** 変えてから server に送るまで（ms） */
const PUSH_DELAY = 500;

type Plan = {
  /** server の値で置き換える項目 */
  apply: [key: string, value: string][];
  /** server にまだないので、ブラウザの値を送る項目 */
  push: [key: string, value: string][];
};

/**
 * server の値（remote）とブラウザの値（local、なければ null）から、することを決める。
 * この画面で変えて、まだ server に届いていないかもしれない項目（pending）は、送る値を優先して触らない
 */
export const planSync = (
  keys: readonly string[],
  remote: Readonly<Record<string, string>>,
  local: Readonly<Record<string, string | null>>,
  pending: ReadonlySet<string>,
): Plan => {
  const plan: Plan = { apply: [], push: [] };
  for (const key of keys) {
    if (pending.has(key)) continue;
    const value = remote[key];
    const stored = local[key] ?? null;
    if (value !== undefined) {
      if (value !== stored) plan.apply.push([key, value]);
    } else if (stored !== null) {
      plan.push.push([key, stored]);
    }
  }
  return plan;
};

// 送るのを待っている値と、そのタイマー
const pending = new Map<string, { value: string; timer: ReturnType<typeof setTimeout> }>();

// 保存に失敗したときの説明（なければ undefined）
let error: string | undefined;
const errorListeners = new Set<() => void>();
const setError = (next: string | undefined) => {
  error = next;
  for (const l of errorListeners) l();
};

/** 設定を server に保存できなかったときの説明 */
export const usePreferenceSyncError = () =>
  [
    useSyncExternalStore(
      (l) => {
        errorListeners.add(l);
        return () => errorListeners.delete(l);
      },
      () => error,
      () => error,
    ),
    () => setError(undefined),
  ] as const;

// 送っている途中の項目（同じ項目を続けて送ることがあるので数える）
const sending = new Map<string, number>();

// 項目ごとの、この画面で変えたか送り終えた順番。読み始めたあとに動いた項目は、読んだ値が古いかもしれない
let touchSeq = 0;
const touched = new Map<string, number>();
const touch = (key: string) => {
  touchSeq += 1;
  touched.set(key, touchSeq);
};

/**
 * server から読んだ値で置き換えてはいけない項目。
 * 送るのを待っている・送っている途中の項目と、読み始めたあと（since より後）に変えたか送り終えた項目
 */
const unsettledKeys = (since: number) => {
  const keys = new Set([...pending.keys(), ...sending.keys()]);
  for (const [key, seq] of touched) if (seq > since) keys.add(key);
  return keys;
};

const send = async (key: string, value: string) => {
  sending.set(key, (sending.get(key) ?? 0) + 1);
  try {
    await putPreference(key, value);
    setError(undefined);
  } catch (e) {
    setError(e instanceof Error ? e.message : String(e));
  } finally {
    const rest = (sending.get(key) ?? 1) - 1;
    if (rest > 0) sending.set(key, rest);
    else sending.delete(key);
    touch(key);
  }
};

const schedule = (key: string, value: string) => {
  touch(key);
  const waiting = pending.get(key);
  if (waiting) clearTimeout(waiting.timer);
  const timer = setTimeout(() => {
    pending.delete(key);
    void send(key, value);
  }, PUSH_DELAY);
  pending.set(key, { value, timer });
};

const readLocal = (key: string) => {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
};

const pull = async () => {
  let remote: Record<string, string>;
  const since = touchSeq;
  try {
    remote = await fetchPreferences();
  } catch {
    // 読めなければブラウザの値のまま使う
    return;
  }
  const stores = syncedStores();
  const keys = stores.map((s) => s.key);
  const local = Object.fromEntries(keys.map((k) => [k, readLocal(k)]));
  const plan = planSync(keys, remote, local, unsettledKeys(since));
  for (const [key, value] of plan.apply) stores.find((s) => s.key === key)?.applyRemote(value);
  for (const [key, value] of plan.push) void send(key, value);
};

/** ログインしている間に一度呼ぶ。返す関数で止める（ログアウトしたとき） */
export const startPreferenceSync = () => {
  setSyncedChangeListener(schedule);
  void pull();
  const onVisible = () => {
    if (document.visibilityState === 'visible') void pull();
  };
  document.addEventListener('visibilitychange', onVisible);
  return () => {
    setSyncedChangeListener(undefined);
    document.removeEventListener('visibilitychange', onVisible);
    // 送るのを待っている値は、止める前に送ってしまう
    for (const [key, { value, timer }] of pending) {
      clearTimeout(timer);
      void send(key, value);
    }
    pending.clear();
  };
};
