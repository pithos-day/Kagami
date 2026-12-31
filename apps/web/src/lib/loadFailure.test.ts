import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { entryScript, loadFailureOf, reloadWhenReachable } from './loadFailure.ts';

const index = (hash: string) =>
  `<head><script>try {} catch {}</script><script type="module" crossorigin src="/assets/index-${hash}.js"></script></head>`;

describe('entryScript', () => {
  it('入り口のファイルを取り出す', () => {
    expect(entryScript(index('abc'))).toBe('/assets/index-abc.js');
  });

  it('Kagami の index.html でなければ undefined', () => {
    expect(entryScript('<h1>Bad Gateway</h1>')).toBeUndefined();
  });
});

describe('loadFailureOf', () => {
  it('入り口のファイルが変わっていれば、更新された', () => {
    expect(loadFailureOf(index('new'), '/assets/index-old.js')).toBe('updated');
  });

  it('同じなら、更新ではない失敗', () => {
    expect(loadFailureOf(index('old'), '/assets/index-old.js')).toBe('failed');
  });

  it('サーバーにつながらないか、別の画面が返ったら、更新とはみなさない', () => {
    expect(loadFailureOf(undefined, '/assets/index-old.js')).toBe('failed');
    expect(loadFailureOf('<h1>Bad Gateway</h1>', '/assets/index-old.js')).toBe('failed');
  });
});

describe('reloadWhenReachable', () => {
  const reload = vi.fn();
  const fetchMock = vi.fn<() => Promise<Response>>();

  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal('window', { location: { reload } });
    vi.stubGlobal('fetch', fetchMock);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.resetAllMocks();
  });

  it('つながるまで待ってから再読み込みする', async () => {
    fetchMock.mockRejectedValueOnce(new TypeError('failed'));
    fetchMock.mockResolvedValueOnce(new Response('', { status: 502 }));
    fetchMock.mockResolvedValueOnce(new Response(index('new')));
    reloadWhenReachable(1000);
    await vi.advanceTimersByTimeAsync(2000);
    expect(reload).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1000);
    expect(reload).toHaveBeenCalledOnce();
  });

  it('取りやめたら再読み込みしない', async () => {
    fetchMock.mockResolvedValue(new Response(index('new')));
    const cancel = reloadWhenReachable(1000);
    cancel();
    await vi.advanceTimersByTimeAsync(5000);
    expect(reload).not.toHaveBeenCalled();
  });
});
