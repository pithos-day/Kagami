import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
  fetchPreferences: vi.fn<() => Promise<Record<string, string>>>(),
  putPreference: vi.fn<(key: string, value: string) => Promise<void>>(),
}));
vi.mock('../api/kagami/preferences.ts', () => api);

const KEY = 'kagami.test.race';

/** 外から終わらせられる Promise */
const deferred = <T>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve };
};

describe('設定の同期（読み込みと変更が重なったとき）', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    const items = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => items.get(k) ?? null,
      setItem: (k: string, v: string) => void items.set(k, v),
      removeItem: (k: string) => void items.delete(k),
    });
    vi.stubGlobal('document', {
      visibilityState: 'visible',
      addEventListener: () => {},
      removeEventListener: () => {},
    });
    vi.resetModules();
    api.fetchPreferences.mockReset();
    api.putPreference.mockReset();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  const setup = async () => {
    const { createStoredStore } = await import('./storedStore.ts');
    const { startPreferenceSync } = await import('./preferenceSync.ts');
    const store = createStoredStore<string>(
      KEY,
      (s) => s ?? 'old',
      (v) => v,
      { sync: true },
    );
    return { store, startPreferenceSync };
  };

  it('読んでいる間に変えて送り終えた項目を、遅れて届いた古い値で戻さない', async () => {
    const { store, startPreferenceSync } = await setup();
    const reading = deferred<Record<string, string>>();
    api.fetchPreferences.mockReturnValue(reading.promise);
    api.putPreference.mockResolvedValue();

    const stop = startPreferenceSync();
    store.set('new');
    await vi.advanceTimersByTimeAsync(600);
    expect(api.putPreference).toHaveBeenCalledWith(KEY, 'new');

    // 変える前に読み始めた返事が、送り終えたあとに届く
    reading.resolve({ [KEY]: 'old' });
    await vi.advanceTimersByTimeAsync(0);
    expect(store.get()).toBe('new');
    stop();
  });

  it('送っている途中に読んだ値でも戻さない', async () => {
    const { store, startPreferenceSync } = await setup();
    api.fetchPreferences.mockResolvedValueOnce({});
    const stop = startPreferenceSync();
    await vi.advanceTimersByTimeAsync(0);

    const writing = deferred<void>();
    api.putPreference.mockReturnValue(writing.promise);
    store.set('new');
    await vi.advanceTimersByTimeAsync(600);

    api.fetchPreferences.mockResolvedValueOnce({ [KEY]: 'old' });
    stop();
    const stopAgain = startPreferenceSync();
    await vi.advanceTimersByTimeAsync(0);
    expect(store.get()).toBe('new');
    writing.resolve();
    stopAgain();
  });

  it('変えていない項目は、server の値で置き換える', async () => {
    const { store, startPreferenceSync } = await setup();
    api.fetchPreferences.mockResolvedValue({ [KEY]: 'remote' });
    const stop = startPreferenceSync();
    await vi.advanceTimersByTimeAsync(0);
    expect(store.get()).toBe('remote');
    stop();
  });
});
