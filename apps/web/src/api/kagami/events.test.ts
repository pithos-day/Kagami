import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

class FakeEventSource {
  static readonly CLOSED = 2;
  static created: FakeEventSource[] = [];
  readyState = 0;
  onopen?: () => void;
  onmessage?: (event: { data: string }) => void;
  onerror?: () => void;
  constructor() {
    FakeEventSource.created.push(this);
  }
  close() {
    this.readyState = FakeEventSource.CLOSED;
  }
}

/** ページを離れた・戻ったときのイベントを送れる window */
const page = new EventTarget();
const show = (persisted: boolean) =>
  page.dispatchEvent(Object.assign(new Event('pageshow'), { persisted }));

const openCount = () =>
  FakeEventSource.created.filter((s) => s.readyState !== FakeEventSource.CLOSED).length;

describe('subscribeEvents', () => {
  beforeEach(() => {
    vi.resetModules();
    FakeEventSource.created = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    vi.stubGlobal('window', page);
  });
  afterEach(() => vi.unstubAllGlobals());

  it('ページを離れたら閉じ、取っておいたページに戻ったらつなぎ直して受け取り続ける', async () => {
    const { subscribeEvents } = await import('./events.ts');
    const onData = vi.fn();
    const unsubscribe = subscribeEvents('/events', onData);
    expect(openCount()).toBe(1);

    page.dispatchEvent(new Event('pagehide'));
    expect(openCount()).toBe(0);

    show(true);
    expect(openCount()).toBe(1);
    FakeEventSource.created.at(-1)?.onmessage?.({ data: '{"n":1}' });
    expect(onData).toHaveBeenCalledExactlyOnceWith({ n: 1 });

    unsubscribe();
    expect(openCount()).toBe(0);
  });

  it('普通に開いたときの pageshow では、つなぎ直さない', async () => {
    const { subscribeEvents } = await import('./events.ts');
    const unsubscribe = subscribeEvents('/events', () => {});
    show(false);
    expect(FakeEventSource.created).toHaveLength(1);
    unsubscribe();
  });
});
