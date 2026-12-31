import { useSyncExternalStore } from 'react';

/**
 * 使うときに読み込むファイル（hls.js・字幕・データ放送）を読み込めなかったことを覚えておく。
 * ファイル名にはハッシュが付くので、開いている間に Kagami が更新されると、前のファイルはなくなって読み込めない。
 * - updated: Kagami が更新された。再読み込みすれば直る
 * - failed: それ以外（通信が切れた、サーバーが止まっているなど）
 */
export type LoadFailure = 'updated' | 'failed';

/** index.html が読み込む入り口のファイル。更新されると名前が変わる */
export const entryScript = (html: string) =>
  /<script\b[^>]*\bsrc="(\/assets\/[^"]+\.js)"/.exec(html)?.[1];

/** いまサーバーにある index.html（latest。取れなければ undefined）と、開いている画面の入り口を比べる */
export const loadFailureOf = (
  latest: string | undefined,
  current: string | undefined,
): LoadFailure => {
  const entry = latest === undefined ? undefined : entryScript(latest);
  return entry !== undefined && current !== undefined && entry !== current ? 'updated' : 'failed';
};

const fetchIndex = async () => {
  try {
    const res = await fetch('/', { cache: 'no-store' });
    return res.ok ? await res.text() : undefined;
  } catch {
    return undefined;
  }
};

let failure: LoadFailure | undefined;
const listeners = new Set<() => void>();
const setFailure = (next: LoadFailure | undefined) => {
  failure = next;
  for (const listener of listeners) listener();
};
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
};

export const useLoadFailure = () => useSyncExternalStore(subscribe, () => failure);
export const clearLoadFailure = () => setFailure(undefined);

/** 読み込みの失敗を見張る。Vite は import() が失敗すると vite:preloadError を送る */
export const watchLoadFailure = () => {
  window.addEventListener('vite:preloadError', async () => {
    const current = entryScript(document.documentElement.outerHTML);
    setFailure(loadFailureOf(await fetchIndex(), current));
  });
};

/**
 * サーバーにつながるのを待ってから再読み込みする。操作する人のいない TV の画面で使う
 * （つながらないまま再読み込みすると、ブラウザのエラーの画面で止まってしまう）。返した関数で取りやめる
 */
export const reloadWhenReachable = (intervalMs: number) => {
  let timer: ReturnType<typeof setTimeout>;
  let cancelled = false;
  const tick = async () => {
    const reachable = (await fetchIndex()) !== undefined;
    if (cancelled) return;
    if (reachable) window.location.reload();
    else timer = setTimeout(() => void tick(), intervalMs);
  };
  timer = setTimeout(() => void tick(), intervalMs);
  return () => {
    cancelled = true;
    clearTimeout(timer);
  };
};
